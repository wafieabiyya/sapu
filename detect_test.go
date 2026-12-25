package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func (b *box) row(id string) (row, bool) {
	rows := b.collect(nil)
	i := slices.IndexFunc(rows, func(r row) bool { return r.item.id == id })
	if i < 0 {
		return row{}, false
	}
	return rows[i], true
}

func TestDetectsCachesOfAnyApp(t *testing.T) {
	b := newBox(t)
	b.installed = []installedApp{{"Telegram", "ru.keepcoder.Telegram"}, {"Docker", "com.docker.docker"},
		{"Adobe Photoshop 2026", "com.adobe.Photoshop"}}
	caches := []string{
		b.fill("Library/Caches/ru.keepcoder.Telegram", 1100),
		b.fill("Library/Caches/ru.keepcoder.Telegram.helper", 1100),
		b.fill("Library/Containers/ru.keepcoder.Telegram/Data/Library/Caches/images", 1100),
		b.fill("Library/Group Containers/6N38VWS5BX.ru.keepcoder.Telegram/Library/Caches/media", 1100),
		b.fill(as+"/Telegram/Code Cache", 1100),
	}
	r, ok := b.row("telegram")
	if !ok || r.item.name != "Telegram cache" || r.item.level != review || r.kb < 5*1100 {
		t.Fatalf("telegram: %v %+v", ok, r)
	}
	slices.Sort(r.paths)
	slices.Sort(caches)
	if !slices.Equal(r.paths, caches) {
		t.Errorf("paths: %v", r.paths)
	}
	b.fill(as+"/Docker Desktop/Cache", 1100)
	b.fill("Library/Caches/Adobe/x", 1100)
	b.fill("Library/Caches/com.gone.App", 1100)
	b.fill("Library/Caches/GeoServices", 1100) // no app, and it could belong to macOS
	for id, name := range map[string]string{"docker": "Docker cache", "adobe": "Adobe cache", "com-gone-app": "com.gone.App cache"} {
		if r, ok := b.row(id); !ok || r.item.name != name {
			t.Errorf("%s: %v %q", id, ok, r.item.name)
		}
	}
	if _, out := b.cli("scan"); strings.Contains(out, "GeoServices") {
		t.Error("a folder of unknown origin was listed")
	}
}

func TestDetectedCachesAreNeverPickedForYou(t *testing.T) {
	b := newBox(t)
	b.installed = []installedApp{{"Telegram", "ru.keepcoder.Telegram"}}
	cache := b.fill("Library/Containers/ru.keepcoder.Telegram/Data/Library/Caches/images", 2048)
	chats := b.fill("Library/Containers/ru.keepcoder.Telegram/Data/Documents", 2048)
	b.cli("clean", "--yes")
	b.cli("clean", "--only", "telegram", "--yes")
	b.kept(cache)
	if m := openMenu(b); len(m.selection()) != 0 {
		t.Error("a detected cache was selected in the menu")
	}
	b.answer("yes", "clean", "--only", "telegram")
	b.gone(cache)
	b.kept(chats, filepath.Dir(cache)) // the app expects its Caches folder to exist
}

func TestCachesOfMacOSAreNeverTouched(t *testing.T) {
	b := newBox(t)
	b.installed = []installedApp{{"Numbers", "com.apple.iWork.Numbers"}}
	for _, p := range []string{"Library/Caches/com.apple.Music", "Library/Caches/COM.APPLE.x",
		"Library/Containers/com.apple.iWork.Numbers/Data/Library/Caches/x",
		"Library/Group Containers/group.com.apple.notes/Library/Caches/x",
		"Library/Group Containers/243LU875E5.groups.com.apple.podcasts/Library/Caches/x"} {
		full := b.fill(p, 2048)
		if b.remove(full) == nil {
			t.Errorf("deleted %s", p)
		}
		b.kept(full)
	}
	if rows := b.collect(nil); len(rows) != 0 {
		t.Errorf("listed: %s", ids(rows))
	}
}

func TestOnlyCacheFoldersOfAnAppCanBeDeleted(t *testing.T) {
	b := newBox(t)
	for _, p := range []string{"Library/Caches", as + "/Foo", as + "/Foo/Data", as + "/Foo/Local Storage",
		"Library/Containers/com.foo.App", "Library/Containers/com.foo.App/Data", "Library/Containers/com.foo.App/Data/Library/Caches",
		"Library/Preferences/com.foo.App", as + "/Foo/Partitions/a/IndexedDB", "Library/Caches/Google"} {
		full := b.fill(p, 1)
		if b.remove(full) == nil {
			t.Errorf("deleted %s", p)
		}
		b.kept(full)
	}
}

func TestDetectedCachesAreNotListedTwice(t *testing.T) {
	b := newBox(t)
	b.installed = []installedApp{{"Google Chrome", "com.google.Chrome"}, {"Spotify", "com.spotify.client"},
		{"Slack", "com.tinyspeck.slackmacgap"}}
	for _, i := range catalog {
		for _, p := range i.patterns {
			b.fill(strings.ReplaceAll(p, "*", "x"), 1)
		}
	}
	b.fill("Library/Caches/com.tinyspeck.slackmacgap", 1100)
	owner, seen := map[string]string{}, map[string]bool{}
	for _, r := range b.collect(nil) {
		if seen[r.item.id] {
			t.Errorf("two items share the ID %s", r.item.id)
		}
		seen[r.item.id] = true
		for _, p := range r.paths {
			for q, other := range owner {
				if p == q || strings.HasPrefix(p, q+"/") || strings.HasPrefix(q, p+"/") {
					t.Errorf("%s (%s) overlaps %s (%s)", p, r.item.id, q, other)
				}
			}
			owner[p] = r.item.id
		}
	}
	if !seen["slack-cache"] {
		t.Error("the second Slack cache got lost")
	}
}

func TestRunningDetectedAppIsSkipped(t *testing.T) {
	for _, process := range []string{
		"/Applications/Telegram.app/Contents/MacOS/Telegram",
		"/x/helper --user-data-dir=/Users/me/Library/Application Support/Telegram --type=gpu",
		"/Library/PrivilegedHelperTools/ru.keepcoder.Telegram.agent",
	} {
		b := newBox(t)
		b.installed = []installedApp{{"Telegram", "ru.keepcoder.Telegram"}}
		cache := b.fill("Library/Caches/ru.keepcoder.Telegram", 2048)
		b.fill(as+"/Telegram/Cache", 1)
		b.processes = []string{process}
		if r, _ := b.row("telegram"); !r.inUse {
			t.Errorf("not seen as running: %s", process)
		}
		b.answer("yes", "clean", "--only", "telegram")
		b.kept(cache)
	}
}

func TestFoldersWithoutAccessCannotBePicked(t *testing.T) {
	b := newBox(t)
	safari := b.fill("Library/Caches/com.apple.Safari", 2048)
	b.must(os.Chmod(safari, 0))
	t.Cleanup(func() { _ = os.Chmod(safari, 0o755) })
	_, out := b.cli("scan")
	b.has(out, "no access", "needs Full Disk Access", "Privacy & Security")
	_, out = b.cli("clean", "--yes")
	b.has(out, "macOS does not allow it", "Nothing to delete")
	m := openMenu(b)
	press(m, "space", "a", "enter")
	if m.screen != picking || len(m.selection()) != 0 {
		t.Error("an unreadable item was selected")
	}
	b.has(ansi.Strip(m.View().Content), "needs Full Disk Access")
}

func TestOddFolderNamesAreHarmless(t *testing.T) {
	b := newBox(t)
	b.fill(as+"/we(ird\x1b[31m/Cache", 1100)
	b.fill(as+"/***/Cache", 1100)
	_, out := b.cli("scan")
	b.has(out, "we(ird?[31m cache", "*** cache")
	if strings.Contains(out, "\x1b") {
		t.Errorf("raw escape code: %q", out)
	}
}

func TestReadsInstalledApps(t *testing.T) {
	b := newBox(t)
	b.write("Applications/Tools/My App.app/Contents/Info.plist", `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>CFBundleName</key><string>x</string><key>CFBundleIdentifier</key><string>com.my.App</string></dict></plist>`)
	if !slices.Contains(installedApps(b.home), installedApp{"My App", "com.my.App"}) {
		t.Error("did not read the bundle ID")
	}
}
