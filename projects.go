package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var projectRoots = []string{"Work", "Projects", "playground", "Development", "Developer", "Code",
	"code", "dev", "src", "Sites", "Documents/GitHub", ".local/share/opencode/worktree"}

var jsLockfiles = []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb"}

type repo struct {
	path     string
	deps     []string // node_modules, virtualenvs, vendor, .next
	links    []string // node_modules that are symlinks
	packages []string // folders with a package.json and a lockfile
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (a *app) roots(folders []string) []string {
	var found []string
	if len(folders) > 0 {
		for _, f := range folders {
			if abs, err := filepath.Abs(f); err == nil {
				found = append(found, abs)
			}
		}
		return found
	}
	var infos []os.FileInfo
	for _, r := range projectRoots {
		p := filepath.Join(a.home, r)
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() ||
			slices.ContainsFunc(infos, func(i os.FileInfo) bool { return os.SameFile(i, info) }) {
			continue // missing, or the same folder in another case (Code, code)
		}
		infos = append(infos, info)
		found = append(found, p)
	}
	return found
}

func findRepos(roots []string) []*repo {
	var repos []*repo
	var visit func(dir string, owner *repo, depth int)
	visit = func(dir string, owner *repo, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		names := map[string]bool{}
		for _, e := range entries {
			names[e.Name()] = true
		}
		if names[".git"] {
			owner, depth = &repo{path: dir}, 0
			repos = append(repos, owner)
		}
		if owner != nil && names["package.json"] &&
			slices.ContainsFunc(jsLockfiles, func(l string) bool { return names[l] }) {
			owner.packages = append(owner.packages, dir)
		}
		for _, e := range entries {
			name, p := e.Name(), filepath.Join(dir, e.Name())
			if owner != nil && name == "node_modules" && e.Type()&os.ModeSymlink != 0 {
				owner.links = append(owner.links, p)
			}
			if !e.IsDir() {
				continue
			}
			isDep := false
			switch name {
			case ".git", "Library":
				continue
			case "node_modules", ".next":
				isDep = true
			case ".venv", "venv":
				isDep = exists(filepath.Join(p, "pyvenv.cfg"))
			case "vendor":
				isDep = names["composer.json"]
			default:
				if depth < 5 {
					visit(p, owner, depth+1)
				}
				continue
			}
			if owner != nil && isDep {
				owner.deps = append(owner.deps, p)
			}
		}
	}
	for _, r := range roots {
		visit(r, nil, 0)
	}
	return repos
}

// gitDir finds a repo's git folder by reading files. Running git here could execute repo config.
func gitDir(r string) string {
	dot := filepath.Join(r, ".git")
	if target, ok := strings.CutPrefix(readSmall(dot), "gitdir: "); ok {
		target = strings.TrimSpace(target)
		if filepath.IsAbs(target) {
			return target
		}
		return filepath.Join(r, target)
	}
	return dot
}

// sharedGitDir is the same folder for every worktree of one repo.
func sharedGitDir(r string) string {
	g := gitDir(r)
	if common := strings.TrimSpace(readSmall(filepath.Join(g, "commondir"))); filepath.IsAbs(common) {
		g = common
	} else {
		g = filepath.Join(g, common)
	}
	if real, err := filepath.EvalSymlinks(g); err == nil {
		return real
	}
	return g
}

var reflogTime = regexp.MustCompile(`(?m)> (\d+) [+-]\d{4}(?:\t|$)`)

// lastActive is when HEAD last moved on this Mac: a commit, checkout, merge or clone.
func lastActive(r string) (time.Time, bool) {
	path := filepath.Join(gitDir(r), "logs/HEAD")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	const tail = 64 << 10 // the log grows forever, only its end matters
	if info.Size() > tail {
		_, _ = f.Seek(-tail, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, tail))
	m := reflogTime.FindAllSubmatch(b, -1)
	if len(m) == 0 {
		return time.Time{}, false
	}
	sec, err := strconv.ParseInt(string(m[len(m)-1][1]), 10, 64)
	return time.Unix(sec, 0), err == nil
}

func (a *app) daysAgo(r string) (days int, ok bool) {
	t, ok := lastActive(r)
	return int(a.now().Sub(t).Hours() / 24), ok
}

func (a *app) projects(folders []string, activeDays int) int {
	repos := findRepos(a.roots(folders))
	var all []string
	linked, copies := map[string]int{}, map[string]int{}
	key := func(r *repo, dep string) string {
		return sharedGitDir(r.path) + "\x00" + strings.TrimPrefix(dep, r.path)
	}
	for _, r := range repos {
		all = append(all, r.deps...)
		for _, l := range r.links {
			if real, err := filepath.EvalSymlinks(l); err == nil {
				linked[real]++
			}
		}
		for _, d := range r.deps {
			copies[key(r, d)]++
		}
	}
	sizes := measure(all, nil)
	type line struct {
		kb        int64
		age, path string
		notes     []string
	}
	var lines []line
	var sum int64
	for _, r := range repos {
		days, known := a.daysAgo(r.path)
		for _, d := range r.deps {
			kb := sizes[d].kb
			if kb < 50*1024 {
				continue
			}
			l := line{kb: kb, age: "?", path: a.short(d)}
			if !known {
				l.notes = append(l.notes, "activity unknown")
			} else {
				l.age = fmt.Sprintf("%dd ago", days)
				if days <= activeDays {
					l.notes = append(l.notes, "ACTIVE")
				}
			}
			real, _ := filepath.EvalSymlinks(d)
			if n := linked[real]; n > 0 {
				l.notes = append(l.notes, fmt.Sprintf("also used by %d other folder(s)", n))
			}
			if copies[key(r, d)] == 1 {
				l.notes = append(l.notes, "only install")
			}
			lines = append(lines, l)
			sum += kb
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].kb > lines[j].kb })
	a.println(a.bold("Project dependencies over 50 MB: " + size(sum)))
	for _, l := range lines {
		a.printf("  %8s  %9s  %s\n%23s%s\n", size(l.kb), l.age, l.path, "", a.dim(strings.Join(l.notes, ", ")))
	}
	a.println("\nReport only. Delete the ones from finished projects yourself, they can be reinstalled.")
	return 0
}

// missingPackages looks dependencies up like Node does, from folder up to the repo root.
func missingPackages(folder, repoRoot string) (deps map[string]bool, missing int) {
	var pkg struct{ Dependencies, DevDependencies map[string]any }
	if json.Unmarshal([]byte(readSmall(filepath.Join(folder, "package.json"))), &pkg) != nil {
		return nil, 0
	}
	deps = map[string]bool{}
	for _, m := range []map[string]any{pkg.Dependencies, pkg.DevDependencies} {
		for name := range m {
			deps[name] = true
		}
	}
	if exists(filepath.Join(folder, ".pnp.cjs")) { // Yarn PnP has no node_modules by design
		return deps, 0
	}
	for name := range deps {
		found := false
		for d := folder; !found; d = filepath.Dir(d) {
			found = exists(filepath.Join(d, "node_modules", name))
			if d == repoRoot || d == filepath.Dir(d) {
				break
			}
		}
		if !found {
			missing++
		}
	}
	return deps, missing
}

// check finds active projects whose dependencies are gone, for example after a cleanup.
func (a *app) check(folders []string, activeDays int) int {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	active := 0
	for _, r := range findRepos(a.roots(folders)) {
		if days, ok := a.daysAgo(r.path); !ok || days >= activeDays {
			continue
		}
		active++
		for _, p := range r.packages {
			deps, missing := missingPackages(p, r.path)
			switch {
			case missing > 0 && missing == len(deps):
				add("dependencies not installed: %s", a.short(p))
			case missing > 0:
				add("%d of %d packages missing: %s", missing, len(deps), a.short(p))
			case (deps["playwright"] || deps["@playwright/test"]) &&
				!exists(filepath.Join(a.home, "Library/Caches/ms-playwright")):
				add("Playwright browsers not installed: %s", a.short(p))
			}
		}
		for _, l := range r.links {
			if !exists(l) {
				add("broken link: %s", a.short(l))
			}
		}
		for _, d := range r.deps {
			if b := filepath.Base(d); (b == ".venv" || b == "venv") && !exists(filepath.Join(d, "bin/python")) {
				add("broken Python virtualenv: %s", a.short(d))
			}
		}
	}
	a.printf("Checked %d repos active in the last %d days.\n", active, activeDays)
	for _, p := range problems {
		a.println(a.warn("  " + p))
	}
	if len(problems) > 0 {
		return 1
	}
	a.println("  All dependencies found.")
	return 0
}
