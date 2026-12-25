package main

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// chromiumCaches are the folders every Chromium or Electron app fills and rebuilds by itself.
var chromiumCaches = []string{"Cache", "Cache.noindex", "Code Cache", "GPUCache", "Service Worker/CacheStorage"}

// cacheSpots are the places macOS apps keep caches. The first * is always the owner of the cache.
// Together with the catalog this is everything sapu can delete.
var cacheSpots = func() []string {
	spots := []string{
		"Library/Caches/*",
		"Library/Containers/*/Data/Library/Caches/*",
		"Library/Group Containers/*/Library/Caches/*",
	}
	for _, c := range chromiumCaches {
		spots = append(spots, as+"/*/"+c, as+"/*/Partitions/*/"+c)
	}
	return spots
}()

// owner returns who a cache belongs to: a bundle ID or a folder name.
func owner(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) < 3 { // Library/Caches/x is the shortest one
		return ""
	}
	return parts[2]
}

func ownedByMacOS(owner string) bool { return strings.Contains(strings.ToLower(owner), "com.apple.") }

var escapeGlob = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// findCaches expands one cache spot. It leaves out macOS before looking inside, because macOS
// checks the permission of each of its hundreds of folders, which takes seconds.
func (a *app) findCaches(spot string) (found []string) {
	base, rest, _ := strings.Cut(spot, "/*")
	entries, _ := os.ReadDir(filepath.Join(a.home, base))
	for _, e := range entries {
		if e.IsDir() && !ownedByMacOS(e.Name()) {
			found = append(found, a.glob(base+"/"+escapeGlob.Replace(e.Name())+rest)...)
		}
	}
	return found
}

// isAppCache reports whether a home-relative path is a cache of a third-party app.
// Caches of macOS itself are never touched.
func isAppCache(rel string) bool {
	if o := owner(rel); o == "" || ownedByMacOS(o) || overlapsCatalog(rel) {
		return false
	}
	return slices.ContainsFunc(cacheSpots, func(s string) bool { ok, _ := path.Match(s, rel); return ok })
}

// overlapsCatalog keeps detected caches apart from catalog items, in both directions.
func overlapsCatalog(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, i := range catalog {
		for _, p := range i.patterns {
			pattern := strings.Split(p, "/")
			n := min(len(parts), len(pattern))
			same := true
			for k := 0; k < n && same; k++ {
				same, _ = path.Match(pattern[k], parts[k])
			}
			if same {
				return true
			}
		}
	}
	return false
}

type installedApp struct{ name, id string }

var (
	plistID   = regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`)
	bundleID  = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9_-]+){2,}$`)
	teamID    = regexp.MustCompile(`^([0-9A-Z]{10}\.)?(group\.)?`)
	notInSlug = regexp.MustCompile(`[^a-z0-9]+`)
)

// installedApps lists the apps in /Applications and ~/Applications with their bundle IDs.
func installedApps(home string) []installedApp {
	var bundles []string
	for _, d := range []string{"/Applications", filepath.Join(home, "Applications")} {
		for _, p := range []string{"*.app", "*/*.app"} {
			found, _ := filepath.Glob(filepath.Join(d, p))
			bundles = append(bundles, found...)
		}
	}
	apps := make([]installedApp, len(bundles))
	limit := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, b := range bundles {
		limit <- struct{}{}
		wg.Go(func() {
			defer func() { <-limit }()
			apps[i].name = strings.TrimSuffix(filepath.Base(b), ".app")
			xml, _ := output(10*time.Second, "/usr/bin/plutil", "-convert", "xml1", "-o", "-",
				filepath.Join(b, "Contents/Info.plist"))
			if m := plistID.FindStringSubmatch(xml); m != nil {
				apps[i].id = m[1]
			}
		})
	}
	wg.Wait()
	return apps
}

// findApp matches a cache owner to an installed app. running is a pattern for its processes.
func findApp(owner string, apps []installedApp) (name, running string) {
	key := strings.ToLower(teamID.ReplaceAllString(owner, ""))
	if key == "" {
		return "", ""
	}
	best := 0
	for _, a := range apps { // com.foo.App also owns com.foo.App.helper
		id := strings.ToLower(a.id)
		if len(id) > best && (key == id || strings.HasPrefix(key, id+".")) {
			best, name = len(id), a.name
		}
	}
	for _, a := range apps { // "Docker Desktop" belongs to "Docker"
		if n := strings.ToLower(a.name); name == "" && (key == n || strings.HasPrefix(key, n+" ")) {
			name = a.name
		}
	}
	if name != "" {
		return name, "/" + regexp.QuoteMeta(name) + `\.app/`
	}
	for _, a := range apps { // "Adobe" belongs to "Adobe Photoshop 2026" and its siblings
		if strings.HasPrefix(strings.ToLower(a.name), key+" ") {
			return a.name[:len(key)], "/" + regexp.QuoteMeta(a.name[:len(key)]) + ` [^/]*\.app/`
		}
	}
	return "", ""
}

// detect finds the caches of every other app, one item per app. They are all review items:
// a few apps keep things in a cache folder that you would miss.
func (a *app) detect() (items []item, paths map[string][]string) {
	apps := a.apps()
	paths = map[string][]string{}
	index := map[string]int{}        // app name to item
	running := map[string][]string{} // item ID to process patterns
	taken := map[string]bool{}
	for _, i := range catalog {
		taken[i.id] = true
	}
	for _, spot := range cacheSpots {
		for _, p := range a.findCaches(spot) {
			rel, _ := filepath.Rel(a.home, p)
			if info, err := os.Lstat(p); err != nil || !info.IsDir() || !isAppCache(rel) {
				continue
			}
			who := owner(rel)
			name, process := findApp(who, apps)
			note := "Usually rebuilt by the app, but check first"
			if name == "" {
				// Without an app, only trust names that cannot belong to macOS.
				if !strings.HasPrefix(rel, as+"/") && !bundleID.MatchString(teamID.ReplaceAllString(who, "")) {
					continue
				}
				name, note = who, "No matching app found, check first"
			}
			n, known := index[name]
			if !known {
				id := strings.Trim(notInSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
				if id == "" {
					id = "app"
				}
				for taken[id] {
					id += "-cache"
				}
				taken[id] = true
				n = len(items)
				index[name] = n
				items = append(items, item{id: id, name: cleanText(name) + " cache", level: review, note: note})
			}
			id := items[n].id
			paths[id] = append(paths[id], p)
			// Helpers of an app often only show its bundle ID or data folder.
			for _, g := range []string{process, `(^|[/= ])` + regexp.QuoteMeta(who) + `($|[/. ])`} {
				if g != "" && !slices.Contains(running[id], g) {
					running[id] = append(running[id], g)
				}
			}
		}
	}
	for n := range items {
		items[n].process = re("(?i)" + strings.Join(running[items[n].id], "|"))
	}
	return items, paths
}
