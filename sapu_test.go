package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// box is a sapu running in a fake home. Your real home is never touched.
type box struct {
	*app
	t         *testing.T
	processes []string
	psErr     error
	points    []string
	installed []installedApp
	mountErr  error
}

func newBox(t *testing.T) *box {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &box{t: t, points: []string{"/"}}
	b.app = &app{home: home, euid: 501, now: time.Now, sleep: func(time.Duration) {},
		processes: func() ([]string, error) { return b.processes, b.psErr },
		mounts:    func() ([]string, error) { return b.points, b.mountErr },
		apps:      func() []installedApp { return b.installed }}
	return b
}

func (b *box) at(rel string) string { return filepath.Join(b.home, rel) }

func (b *box) fill(rel string, kb int) string {
	b.t.Helper()
	data := make([]byte, kb*1024)
	_, _ = rand.Read(data)
	b.must(os.MkdirAll(b.at(rel), 0o755))
	b.must(os.WriteFile(filepath.Join(b.at(rel), "data.bin"), data, 0o644))
	return b.at(rel)
}

func (b *box) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) write(rel, text string) {
	b.t.Helper()
	b.must(os.MkdirAll(filepath.Dir(b.at(rel)), 0o755))
	b.must(os.WriteFile(b.at(rel), []byte(text), 0o644))
}

// cli runs a command without a terminal.
func (b *box) cli(args ...string) (int, string) {
	var out bytes.Buffer
	b.interactive, b.in, b.out = false, strings.NewReader(""), &out
	return b.run(args), out.String()
}

// answer runs a command in a terminal where the user types text.
func (b *box) answer(text string, args ...string) (int, string) {
	var out bytes.Buffer
	b.interactive, b.in, b.out = true, strings.NewReader(text+"\n"), &out
	return b.run(args), out.String()
}

func (b *box) git(dir string, args ...string) {
	b.t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if out, err := c.CombinedOutput(); err != nil {
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (b *box) kept(paths ...string) {
	b.t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			b.t.Errorf("should have been kept: %s", p)
		}
	}
}

func (b *box) gone(paths ...string) {
	b.t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil {
			b.t.Errorf("should have been deleted: %s", p)
		}
	}
}

func (b *box) code(want, got int) {
	b.t.Helper()
	if want != got {
		b.t.Errorf("exit code %d, want %d", got, want)
	}
}

func (b *box) has(out string, texts ...string) {
	b.t.Helper()
	for _, s := range texts {
		if !strings.Contains(out, s) {
			b.t.Errorf("missing %q in:\n%s", s, out)
		}
	}
}

func TestOnlySafeItemsAreDeleted(t *testing.T) {
	b := newBox(t)
	npm, avd, npx := b.fill(".npm/_cacache", 2048), b.fill(".android/avd", 2048), b.fill(".npm/_npx", 2048)
	code, _ := b.cli("clean", "--yes")
	b.code(0, code)
	b.gone(npm)
	b.kept(avd, npx)
}

func TestTopLevelCatalogFolder(t *testing.T) {
	b := newBox(t)
	dart := b.fill(".dartServer", 2048)
	b.cli("clean", "--yes")
	b.gone(dart)
}

func TestReviewItemsNeedConfirmationEvenWithYes(t *testing.T) {
	b := newBox(t)
	avd := b.fill(".android/avd", 2048)
	b.answer("no", "clean", "--only", "android-emulator", "--yes")
	b.cli("clean", "--only", "android-emulator", "--yes")
	b.kept(avd)
	b.answer("yes", "clean", "--only", "android-emulator")
	b.gone(avd)
}

func TestDryRunAndCancelDeleteNothing(t *testing.T) {
	b := newBox(t)
	npm := b.fill(".npm/_cacache", 2048)
	b.cli("clean", "--dry-run", "--yes")
	b.answer("", "clean")
	b.answer("y", "clean")
	b.kept(npm)
}

func TestRefusesWithoutATerminal(t *testing.T) {
	b := newBox(t)
	npm := b.fill(".npm/_cacache", 2048)
	code, _ := b.cli("clean")
	b.code(1, code)
	b.kept(npm)
}

func TestRunningAppIsSkipped(t *testing.T) {
	b := newBox(t)
	chrome := b.fill("Library/Caches/Google/Chrome", 2048)
	b.processes = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
	b.cli("clean", "--yes")
	b.kept(chrome)
}

func TestUnreadableProcessListCountsAsInUse(t *testing.T) {
	b := newBox(t)
	chrome := b.fill("Library/Caches/Google/Chrome", 2048)
	b.psErr = errors.New("ps failed")
	b.cli("clean", "--yes")
	b.kept(chrome)
}

func TestSymlinkedTargetsAreNotFollowed(t *testing.T) {
	b := newBox(t)
	keep := b.fill("Documents/keep", 2048)
	b.must(os.Mkdir(b.at(".npm"), 0o755))
	b.must(os.Symlink("../Documents/keep", b.at(".npm/_cacache"))) // the target is a symlink
	b.must(os.Symlink("Documents", b.at(".cache")))                // its parent is a symlink
	torch := b.fill("Documents/torch", 2048)
	for _, p := range []string{".npm/_cacache", ".cache/torch"} {
		if err := b.remove(b.at(p)); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Errorf("remove(%s) = %v, want a symlink error", p, err)
		}
	}
	b.cli("clean", "--yes")
	b.answer("yes", "clean", "--only", "torch")
	b.kept(b.at(".npm/_cacache"), filepath.Join(keep, "data.bin"), filepath.Join(torch, "data.bin"))
}

func TestSymlinksInsideACacheAreNotFollowed(t *testing.T) {
	b := newBox(t)
	keep, npm := b.fill("Documents/keep", 2048), b.fill(".npm/_cacache", 2048)
	b.must(os.Symlink(keep, filepath.Join(npm, "link")))
	b.cli("clean", "--yes")
	b.gone(npm)
	b.kept(filepath.Join(keep, "data.bin"))
}

func TestAppDataNextToACacheIsKept(t *testing.T) {
	b := newBox(t)
	base := as + "/Postman/Partitions/abc"
	cache, data := b.fill(base+"/Cache", 2048), b.fill(base+"/IndexedDB", 2048)
	history := b.fill(as+"/Code/User/History", 2048)
	b.cli("clean", "--yes")
	b.gone(cache)
	b.kept(data, history)
}

func TestExcludeAndUnknownID(t *testing.T) {
	b := newBox(t)
	npm, uv := b.fill(".npm/_cacache", 2048), b.fill(".cache/uv", 2048)
	for _, args := range [][]string{{"clean", "--only", "nope", "--yes"}, {"clean", "--yse"}, {"clean", "npm"}, {"nope"}} {
		code, _ := b.cli(args...)
		b.code(2, code)
	}
	b.cli("clean", "--yes", "--exclude", "npm")
	b.kept(npm)
	b.gone(uv)
}

func TestRefusesSudoAndForeignHome(t *testing.T) {
	b := newBox(t)
	npm := b.fill(".npm/_cacache", 2048)
	b.euid = 0
	code, _ := b.cli("clean", "--yes")
	b.code(2, code)
	b.kept(npm)
	b.euid = 501
	for _, home := range []string{"/", "", "."} {
		b.home = home
		code, _ = b.cli("clean", "--yes")
		b.code(2, code)
	}
}

func TestHistoryRecordsACleanup(t *testing.T) {
	b := newBox(t)
	b.fill(".npm/_cacache", 2048)
	b.cli("clean", "--yes")
	_, out := b.cli("history")
	b.has(out, "npm", "Before", "After")
}

func TestDockerPruneNeverTouchesVolumesOrRemoteHosts(t *testing.T) {
	b := newBox(t)
	var calls []string
	b.docker = func(_ time.Duration, args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "context" {
			return "unix:///var/run/docker.sock\n", nil
		}
		return "ID\tSIZE\nTotal:\t60MB\n", nil
	}
	t.Setenv("DOCKER_HOST", "")
	code, out := b.cli("docker", "--prune", "--yes")
	b.code(0, code)
	b.has(out, "builder prune: Total: 60MB")
	if !slices.Contains(calls, "builder prune -af") {
		t.Errorf("build cache was not pruned: %v", calls)
	}
	for _, c := range calls {
		if strings.Contains(c, "volume") || strings.Contains(c, "system prune") {
			t.Errorf("must never run: docker %s", c)
		}
	}
	calls = nil
	t.Setenv("DOCKER_HOST", "ssh://root@production")
	code, _ = b.cli("docker", "--prune", "--yes")
	b.code(2, code)
	if len(calls) > 0 {
		t.Errorf("remote host was contacted: %v", calls)
	}
}

func TestProjectsFlagsInstallsThatAreStillNeeded(t *testing.T) {
	b := newBox(t)
	b.write("Work/app/package.json", `{"dependencies":{"x":"1"}}`)
	b.write("Work/app/package-lock.json", "{}")
	b.git(b.at("Work/app"), "init")
	b.git(b.at("Work/app"), "add", ".")
	b.git(b.at("Work/app"), "commit", "-m", "a")
	b.git(b.at("Work/app"), "worktree", "add", b.at("Work/wt"))
	modules := b.fill("Work/wt/node_modules", 60000)
	b.fill("Work/wt/node_modules/x", 1)
	b.must(os.Symlink(modules, b.at("Work/app/node_modules")))
	_, out := b.cli("projects")
	b.has(out, "ACTIVE", "also used by 1 other folder", "only install")
	code, _ := b.cli("check")
	b.code(0, code)
	b.must(os.RemoveAll(modules))
	code, out = b.cli("check")
	b.code(1, code)
	b.has(out, "broken link", "dependencies not installed: ~/Work/wt")

	// A second install of the same project means the first one is no longer the only one.
	b.must(os.Remove(b.at("Work/app/node_modules")))
	b.fill("Work/app/node_modules", 60000)
	b.fill("Work/wt/node_modules", 60000)
	if _, out = b.cli("projects"); strings.Contains(out, "only install") {
		t.Errorf("two installs, but one is called the only one:\n%s", out)
	}
}

func TestCheckIsNotFooledByNodeModulesAtTheRepoRoot(t *testing.T) {
	b := newBox(t)
	b.write("Work/mono/frontend/package.json", `{"dependencies":{"next":"1"}}`)
	b.write("Work/mono/frontend/package-lock.json", "{}")
	b.git(b.at("Work/mono"), "init")
	b.git(b.at("Work/mono"), "add", ".")
	b.git(b.at("Work/mono"), "commit", "-m", "a")
	b.fill("Work/mono/node_modules/husky", 1)
	_, out := b.cli("check")
	b.has(out, "dependencies not installed: ~/Work/mono/frontend")
}

func TestScanningAProjectNeverRunsGit(t *testing.T) {
	b := newBox(t)
	b.must(os.MkdirAll(b.at("Work/evil"), 0o755))
	b.git(b.at("Work/evil"), "init")
	b.git(b.at("Work/evil"), "commit", "--allow-empty", "-m", "a")
	b.fill("Work/evil/node_modules", 1)
	b.write("bin/git", "#!/bin/sh\ntouch "+b.at("PWNED")+"\n")
	b.must(os.Chmod(b.at("bin/git"), 0o755))
	t.Setenv("PATH", b.at("bin"))
	_, out := b.cli("check")
	b.has(out, "Checked 1 repos")
	b.cli("projects")
	b.gone(b.at("PWNED"))
}

func TestEscapeCodesInNamesAreNotPrinted(t *testing.T) {
	b := newBox(t)
	b.fill("bad\x1b[31mname\u202e", 2048)
	_, out := b.cli("large")
	b.has(out, "bad?[31mname?")
	if strings.ContainsAny(out, "\x1b\u202e") {
		t.Errorf("raw control characters printed: %q", out)
	}
}

func TestMountedDisksAreRefused(t *testing.T) {
	b := newBox(t)
	npm := b.fill(".npm/_cacache", 2048)
	for _, set := range []func(){
		func() { b.points = []string{"/", npm + "/disk"} },
		func() { b.points = []string{"/", npm} },
		func() { b.points = nil }, // the list could not be parsed
		func() { b.points, b.mountErr = []string{"/"}, errors.New("mount failed") },
	} {
		set()
		code, _ := b.cli("clean", "--yes")
		b.code(1, code)
		b.kept(filepath.Join(npm, "data.bin"))
	}
}

func TestSpecialFilesDoNotHangTheScan(t *testing.T) {
	b := newBox(t)
	b.must(os.MkdirAll(b.at("Work/odd"), 0o755))
	for _, f := range []string{".git", "package.json", "package-lock.json"} {
		b.must(syscall.Mkfifo(b.at("Work/odd/"+f), 0o644))
	}
	b.must(os.MkdirAll(b.at("Work/odd2/.git/logs"), 0o755))
	b.must(syscall.Mkfifo(b.at("Work/odd2/.git/logs/HEAD"), 0o644))
	done := make(chan int)
	go func() { code, _ := b.cli("check"); done <- code }()
	select {
	case code := <-done:
		b.code(0, code)
	case <-time.After(5 * time.Second):
		t.Fatal("check hangs on a named pipe")
	}
}

func TestOnlyCatalogPathsCanBeDeleted(t *testing.T) {
	b := newBox(t)
	docs := b.fill("Documents", 1)
	for _, p := range []string{docs, b.home, "/", "/etc", b.at("../x"), b.at("Library"), b.at(".npm")} {
		if err := b.remove(p); err == nil {
			t.Errorf("remove(%q) was allowed", p)
		}
	}
	b.kept(docs, "/etc")
}

func TestReadOnlyFoldersReportAnError(t *testing.T) {
	b := newBox(t)
	npm := b.fill(".npm/_cacache", 2048)
	b.must(os.Chmod(npm, 0o555))
	t.Cleanup(func() { _ = os.Chmod(npm, 0o755) })
	code, out := b.cli("clean", "--yes")
	b.code(1, code)
	b.has(out, "not fully deleted", "permission denied")
}

func TestUsageMatchesDu(t *testing.T) {
	b := newBox(t)
	dir := b.fill("a", 3000)
	b.fill("a/b/c", 500)
	b.must(os.Link(filepath.Join(dir, "data.bin"), filepath.Join(dir, "hard")))
	b.must(os.Symlink("/", filepath.Join(dir, "root")))
	out, err := exec.Command("/usr/bin/du", "-xsk", dir).Output()
	b.must(err)
	want, _ := strconv.ParseInt(strings.Fields(string(out))[0], 10, 64)
	if got, ok := usage(dir); !ok || got != want {
		t.Errorf("usage = %d, du says %d", got, want)
	}
	b.must(os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, ok := usage(dir); ok {
		t.Error("an unreadable folder must not look measured")
	}
}

func TestReadsTheRealSystem(t *testing.T) {
	if points, err := mountPoints(); err != nil || !slices.Contains(points, "/") {
		t.Errorf("mount points: %v %v", points, err)
	}
	if list, err := runningProcesses(); err != nil || len(list) < 5 {
		t.Errorf("processes: %d %v", len(list), err)
	}
	if d := disk(); d.TotalKB == 0 || d.FreeKB > d.TotalKB {
		t.Errorf("disk: %+v", d)
	}
}

// The README promises no network access. Keep the HTTP client out of the binary.
func TestNoHTTPClientIsLinked(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skip("go is not available")
	}
	if deps := strings.Fields(string(out)); slices.Contains(deps, "net/http") {
		t.Error("net/http is linked in")
	}
}
