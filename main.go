// sapu is a macOS disk cleaner that scans first and asks before deleting.
//
// Rules it sticks to:
//   - Only the places in catalog.go and detect.go can be deleted. There is no free-form path input.
//   - Safe items are rebuilt automatically. Review items are never picked for you.
//   - Items whose app is currently running are skipped.
//   - Project dependencies are only reported, and Docker volumes are never touched.
//   - No network access, and nothing inside a scanned project is ever executed.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
)

const version = "0.5.0"

const help = `sapu - macOS disk cleaner: scans first, asks before deleting.

Usage:
  sapu                 pick what to delete from an interactive menu
  sapu scan            scan only, deletes nothing (--json for scripts)
  sapu clean           delete safe items, after you confirm
  sapu docker          Docker usage; --prune for dangling images and build cache
  sapu projects [DIR]  report node_modules, virtualenvs and vendor folders
  sapu check [DIR]     find active projects with missing dependencies
  sapu large           largest folders in your home
  sapu history         free space before and after each cleanup

Options:
  clean     --dry-run        show what would be deleted
            --only ID,ID     only these items, review items included
            --exclude ID,ID  skip these items
            --yes            do not ask, safe items only
  docker    --prune, --yes
  projects  --days N         count a project as active within N days (default 60)
  check     --days N         same (default 30)
  large     --limit N        how many to show (default 20)

  -h, --help, --version
`

// app holds everything that touches the outside world, so tests can replace it.
type app struct {
	home        string
	in          io.Reader
	out         io.Writer
	interactive bool // both ends are a terminal
	color       bool
	processes   func() ([]string, error)
	mounts      func() ([]string, error)
	apps        func() []installedApp
	docker      func(timeout time.Duration, args ...string) (string, error) // nil if not installed
	now         func() time.Time
	sleep       func(time.Duration)
	euid        int
}

func (a *app) println(s string)                  { fmt.Fprintln(a.out, s) }
func (a *app) printf(format string, args ...any) { fmt.Fprintf(a.out, format, args...) }

func (a *app) style(code, s string) string {
	if !a.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (a *app) bold(s string) string { return a.style("1", s) }
func (a *app) dim(s string) string  { return a.style("2", s) }
func (a *app) warn(s string) string { return a.style("33", s) }

func (a *app) confirm(question string) bool {
	if !a.interactive {
		a.println("No terminal to confirm in. Add --yes if you are sure.")
		return false
	}
	a.printf("%s Type 'yes' to continue: ", question)
	line, _ := bufio.NewReader(a.in).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "yes")
}

func (a *app) printDisk() {
	d := disk()
	a.printf("%s free of %s\n", a.bold(size(d.FreeKB)), size(d.TotalKB))
}

func (a *app) printRow(r row) {
	flag := ""
	if r.inUse {
		flag = a.warn("  in use, will be skipped")
	} else if r.blocked() {
		flag = a.warn("  needs Full Disk Access")
	}
	a.printf("  %9s  %-17s %-24s %s%s\n", r.amount(), r.item.id, r.item.name, a.dim(r.item.note), flag)
}

func visible(rows []row) []row {
	return slices.DeleteFunc(slices.Clone(rows), func(r row) bool { return r.kb < minKB && !r.unknown })
}

func (a *app) scan(asJSON bool) int {
	rows := visible(a.collect(nil))
	if asJSON {
		type jsonItem struct {
			ID       string   `json:"id"`
			Level    level    `json:"level"`
			KB       int64    `json:"kb"`
			InUse    bool     `json:"in_use"`
			NoAccess bool     `json:"no_access"`
			Paths    []string `json:"paths"`
		}
		items := []jsonItem{}
		for _, r := range rows {
			items = append(items, jsonItem{r.item.id, r.item.level, r.kb, r.inUse, r.blocked(), r.paths})
		}
		e := json.NewEncoder(a.out)
		e.SetIndent("", "  ")
		_ = e.Encode(map[string]any{"disk": disk(), "items": items})
		return 0
	}
	a.printDisk()
	for _, g := range []struct {
		level level
		title string
	}{{safe, "Safe to delete (sapu clean)"}, {review, "Review first (sapu clean --only ID)"}} {
		group := slices.DeleteFunc(slices.Clone(rows), func(r row) bool { return r.item.level != g.level })
		a.printf("\n%s: %s\n", a.bold(g.title), size(total(group)))
		for _, r := range group {
			a.printRow(r)
		}
		if len(group) == 0 {
			a.println("  nothing found")
		}
	}
	a.printExtras()
	if slices.ContainsFunc(rows, row.blocked) {
		a.println("\n" + accessHint)
	}
	a.println(a.dim("\nSee also: sapu docker, sapu projects, sapu large"))
	return 0
}

const accessHint = "For the items without access, turn on Full Disk Access for your terminal app in\n" +
	"System Settings > Privacy & Security, then open a new window."

var installer = regexp.MustCompile(`(?i)\.(dmg|pkg|iso|xip|pkg\.zip)$`)

func (a *app) appInstalled(name string) bool {
	return slices.ContainsFunc([]string{"/Applications", "/Applications/Utilities",
		filepath.Join(a.home, "Applications")},
		func(d string) bool { return exists(filepath.Join(d, name+".app")) })
}

// printExtras reports what sapu will not delete by itself: leftovers, installers, blocked folders.
func (a *app) printExtras() {
	var found []named
	for _, l := range leftovers {
		if !a.appInstalled(l.name) {
			for _, p := range a.glob(l.path) {
				found = append(found, named{l.name, p})
			}
		}
	}
	downloads, _ := os.ReadDir(filepath.Join(a.home, "Downloads"))
	for _, e := range downloads {
		if installer.MatchString(e.Name()) {
			found = append(found, named{"Installer", filepath.Join(a.home, "Downloads", e.Name())})
		}
	}
	paths := make([]string, len(found))
	for i, f := range found {
		paths[i] = f.path
	}
	sizes := measure(paths, nil)
	found = slices.DeleteFunc(found, func(f named) bool { return sizes[f.path].kb < 50*1024 })
	sort.SliceStable(found, func(i, j int) bool { return sizes[found[i].path].kb > sizes[found[j].path].kb })
	if len(found) > 0 {
		a.printf("\n%s: app not found, or an old installer\n", a.bold("Report only"))
		for _, f := range found {
			a.printf("  %9s  %-22s %s\n", size(sizes[f.path].kb), f.name, a.short(f.path))
		}
	}
	var blocked []string
	for _, b := range oftenBlocked {
		if _, err := os.ReadDir(filepath.Join(a.home, b.path)); errors.Is(err, os.ErrPermission) {
			blocked = append(blocked, b.name)
		}
	}
	if len(blocked) > 0 {
		a.printf("\nBlocked by macOS, check them in System Settings > General > Storage:\n  %s\n",
			strings.Join(blocked, ", "))
	}
}

func (a *app) clean(only, exclude []string, dryRun, yes bool) int {
	rows := a.collect(nil)
	for _, id := range append(slices.Clone(only), exclude...) {
		if !slices.ContainsFunc(catalog, func(i item) bool { return i.id == id }) &&
			!slices.ContainsFunc(rows, func(r row) bool { return r.item.id == id }) {
			a.printf("Unknown ID: %s. See the list with: sapu scan\n", cleanText(id))
			return 2
		}
	}
	var targets []row
	for _, r := range rows {
		picked := r.item.level == safe && (r.kb >= minKB || r.blocked())
		if len(only) > 0 {
			picked = slices.Contains(only, r.item.id) && (r.kb > 0 || r.blocked())
		}
		if !picked || slices.Contains(exclude, r.item.id) {
			continue
		}
		if r.inUse {
			a.printf("Skipped, in use: %s\n", r.item.name)
			continue
		}
		if r.blocked() {
			a.printf("Skipped, macOS does not allow it: %s\n", r.item.name)
			continue
		}
		targets = append(targets, r)
	}
	if len(targets) == 0 {
		a.println("Nothing to delete.")
		return 0
	}
	a.println(a.bold("Will be permanently deleted: " + size(total(targets))))
	for _, r := range targets {
		a.printRow(r)
		for _, p := range r.paths {
			a.println(a.dim("             " + a.short(p)))
		}
	}
	if dryRun {
		a.println("\nDry run, nothing was deleted.")
		return 0
	}
	needsReview := slices.ContainsFunc(targets, func(r row) bool { return r.item.level == review })
	if yes && needsReview {
		a.println("\nReview items always need confirmation, ignoring --yes.")
	}
	if (!yes || needsReview) && !a.confirm("\nThis cannot be undone.") {
		a.println("Cancelled, nothing was deleted.")
		return 1
	}
	before, code := disk(), 0
	var outcomes []outcome
	for _, r := range targets {
		o := a.deleteRow(r)
		outcomes = append(outcomes, o)
		a.printf("  %s\n", o.String())
		for _, e := range o.errs {
			a.println(a.warn("    " + e))
			code = 1
		}
	}
	after := disk()
	if err := a.record(before, after, deletedItems(outcomes)); err != nil {
		a.println(a.warn("  history not saved: " + cleanText(err.Error())))
	}
	a.printf("\nFree space: %s before, %s after\n", size(before.FreeKB), a.bold(size(after.FreeKB)))
	return code
}

func (o outcome) String() string {
	status := "done"
	switch {
	case o.skipped:
		status = "skipped, just opened"
	case len(o.errs) > 0 && o.gone:
		status = "done, with errors"
	case len(o.errs) > 0:
		status = "not fully deleted"
	}
	return fmt.Sprintf("%-24s %s", o.row.item.name, status)
}

func (a *app) large(limit int) int {
	parents := []string{a.home, filepath.Join(a.home, "Library"), filepath.Join(a.home, as),
		filepath.Join(a.home, "Library/Containers")}
	var folders []string
	for _, d := range parents {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if p := filepath.Join(d, e.Name()); e.IsDir() && !slices.Contains(parents, p) {
				folders = append(folders, p)
			}
		}
	}
	sizes := measure(folders, nil)
	sort.SliceStable(folders, func(i, j int) bool { return sizes[folders[i]].kb > sizes[folders[j]].kb })
	a.printDisk()
	var failed []string
	for i, f := range folders {
		if i < limit && sizes[f].kb > 0 {
			a.printf("  %8s  %s\n", size(sizes[f].kb), a.short(f))
		}
		if !sizes[f].ok {
			failed = append(failed, a.short(f))
		}
	}
	if len(failed) > 0 {
		more := ""
		if len(failed) > 8 {
			more = fmt.Sprintf(" and %d more", len(failed)-8)
			failed = failed[:8]
		}
		a.println(a.dim("Not measurable: " + strings.Join(failed, ", ") + more))
	}
	return 0
}

func (a *app) history() int {
	b, err := os.ReadFile(a.historyFile())
	if err != nil {
		a.println("No cleanups yet.")
		return 0
	}
	a.println(a.bold(fmt.Sprintf("%-17s %9s %9s  Items", "Time", "Before", "After")))
	for line := range strings.Lines(string(b)) {
		var e historyEntry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		ids := make([]string, len(e.Items))
		for i, it := range e.Items {
			ids[i] = cleanText(it.ID)
		}
		a.printf("%-17s %9s %9s  %s\n", cleanText(e.Time), size(e.BeforeKB), size(e.AfterKB),
			strings.Join(ids, ", "))
	}
	return 0
}

// parse accepts flags before and after positional arguments.
func parse(f *flag.FlagSet, args []string) (rest []string, err error) {
	for {
		if err := f.Parse(args); err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			return rest, nil
		}
		rest, args = append(rest, f.Arg(0)), f.Args()[1:]
	}
}

func (a *app) run(args []string) int {
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "-h", "--help", "help":
		a.printf("%s", help)
		return 0
	case "--version", "version":
		a.println("sapu " + version)
		return 0
	}
	if a.euid == 0 {
		a.println("Do not run sapu with sudo. Everything it cleans belongs to your own account.")
		return 2
	}
	if !filepath.IsAbs(a.home) || !ownedByMe(a.home) {
		a.println("HOME does not point to your own home folder.")
		return 2
	}

	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	asJSON, dryRun, yes, prune := new(bool), new(bool), new(bool), new(bool)
	only, exclude, days, limit := new(string), new(string), new(int), new(int)
	takesFolders := false
	var do func(rest []string) int
	switch command {
	case "":
		if a.interactive {
			return a.menu()
		}
		return a.scan(false)
	case "scan":
		f.BoolVar(asJSON, "json", false, "")
		do = func([]string) int { return a.scan(*asJSON) }
	case "clean":
		f.StringVar(only, "only", "", "")
		f.StringVar(exclude, "exclude", "", "")
		f.BoolVar(dryRun, "dry-run", false, "")
		f.BoolVar(yes, "yes", false, "")
		do = func([]string) int { return a.clean(splitIDs(*only), splitIDs(*exclude), *dryRun, *yes) }
	case "docker":
		f.BoolVar(prune, "prune", false, "")
		f.BoolVar(yes, "yes", false, "")
		do = func([]string) int { return a.dockerReport(*prune, *yes) }
	case "projects":
		takesFolders = true
		f.IntVar(days, "days", 60, "")
		do = func(rest []string) int { return a.projects(rest, *days) }
	case "check":
		takesFolders = true
		f.IntVar(days, "days", 30, "")
		do = func(rest []string) int { return a.check(rest, *days) }
	case "large":
		f.IntVar(limit, "limit", 20, "")
		do = func([]string) int { return a.large(*limit) }
	case "history":
		do = func([]string) int { return a.history() }
	default:
		a.printf("Unknown command: %s\n\n%s", cleanText(command), help)
		return 2
	}
	rest, err := parse(f, args)
	if errors.Is(err, flag.ErrHelp) {
		a.printf("%s", help)
		return 0
	}
	if err == nil && len(rest) > 0 && !takesFolders {
		err = fmt.Errorf("unexpected argument: %s", rest[0])
	}
	if err != nil {
		a.printf("%s\nSee: sapu --help\n", cleanText(err.Error()))
		return 2
	}
	return do(rest)
}

func main() {
	home, _ := os.UserHomeDir()
	outTTY := term.IsTerminal(os.Stdout.Fd())
	a := &app{
		home: home, in: os.Stdin, out: os.Stdout, euid: os.Geteuid(),
		interactive: outTTY && term.IsTerminal(os.Stdin.Fd()) && os.Getenv("TERM") != "dumb",
		color:       outTTY && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
		processes:   runningProcesses, mounts: mountPoints,
		apps: func() []installedApp { return installedApps(home) }, now: time.Now, sleep: time.Sleep,
	}
	if path, err := exec.LookPath("docker"); err == nil {
		a.docker = func(timeout time.Duration, args ...string) (string, error) {
			return output(timeout, path, args...)
		}
	}
	os.Exit(a.run(os.Args[1:]))
}
