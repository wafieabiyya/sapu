package main

import (
	"path"
	"regexp"
)

type level string

const (
	safe   level = "safe"   // rebuilt automatically
	review level = "review" // can lose data or break a project, always confirmed
)

// item is one thing sapu knows how to delete. Patterns are relative to home.
type item struct {
	id, name string
	level    level
	patterns []string
	process  *regexp.Regexp // skip the item while a matching process runs
	note     string
}

const as = "Library/Application Support"

func re(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// electron lists the standard cache folders of an Electron app, never its logins or documents.
func electron(id, app string) item {
	var patterns []string
	for _, base := range []string{as + "/" + app, as + "/" + app + "/Partitions/*"} {
		for _, c := range []string{"Cache", "Code Cache", "GPUCache", "Service Worker/CacheStorage"} {
			patterns = append(patterns, base+"/"+c)
		}
	}
	return item{id, app + " cache", safe, patterns, re("/" + regexp.QuoteMeta(app) + `\.app/`),
		"Rebuilt when the app opens"}
}

// catalog is the only source of paths that can be deleted.
var catalog = []item{
	{"chrome", "Chrome cache", safe,
		[]string{"Library/Caches/Google/Chrome", "Library/Caches/Google/Chrome-headless"},
		re(`/Google Chrome\.app/Contents/MacOS/Google Chrome`), "Logins and bookmarks are kept"},
	{"google-updater", "Google updater cache", safe, []string{as + "/Google/GoogleUpdater/crx_cache"},
		re(`GoogleUpdater`), "Downloaded again if needed"},
	{"npm", "npm cache", safe, []string{".npm/_cacache"},
		re(`\bnpm (install|ci|i)\b`), "Next npm install is slower"},
	{"pnpm", "pnpm store", safe, []string{"Library/pnpm/store"},
		re(`\bpnpm\b`), "Next pnpm install is slower"},
	{"yarn", "Yarn cache", safe, []string{"Library/Caches/Yarn"},
		re(`\byarn (install|add)\b`), "Next yarn install is slower"},
	{"bun", "Bun cache", safe, []string{".bun/install/cache"},
		re(`\bbun (install|add)\b`), "Next bun install is slower"},
	{"nvm", "nvm downloads", safe, []string{".nvm/.cache"}, nil, "Installed Node versions are kept"},
	{"uv", "uv cache", safe, []string{".cache/uv"},
		re(`\.cache/uv/|(^|/)uvx? `), "uv scripts download their packages once more"},
	{"pip", "pip cache", safe, []string{"Library/Caches/pip"},
		re(`\bpip3? install\b`), "Downloaded again"},
	{"composer", "Composer cache", safe, []string{"Library/Caches/composer"},
		re(`\bcomposer\b`), "Downloaded again"},
	{"homebrew", "Homebrew downloads", safe, []string{"Library/Caches/Homebrew"},
		re(`\bbrew\.(sh|rb)\b`), "Installed packages are kept"},
	{"go-build", "Go build cache", safe, []string{"Library/Caches/go-build"},
		re(`\bgo (build|test|run)\b`), "First build is slower"},
	{"gradle", "Gradle cache", safe, []string{".gradle/caches", ".gradle/wrapper/dists"},
		re(`[Gg]radle`), "First build is slower"},
	{"dart", "Dart and Flutter cache", safe, []string{".dartServer", ".pub-cache/hosted"},
		re(`\b(dart|flutter)\b`), "Downloaded again on pub get"},
	{"xcode", "Xcode DerivedData", safe, []string{"Library/Developer/Xcode/DerivedData"},
		re(`/Xcode\.app/|xcodebuild`), "First build is slower"},
	{"vscode", "VS Code cache", safe,
		[]string{as + "/Code/CachedExtensionVSIXs", as + "/Code/CachedData", as + "/Code/Cache",
			as + "/Code/Code Cache"},
		re(`/Visual Studio Code\.app/`), "Local file history is kept"},
	electron("postman", "Postman"),
	electron("notion", "Notion"),
	electron("slack", "Slack"),
	electron("openchamber", "OpenChamber"),

	{"playwright", "Playwright browsers", review, []string{"Library/Caches/ms-playwright"},
		re(`ms-playwright`), "Projects using it need: npx playwright install"},
	{"huggingface", "Hugging Face models", review, []string{".cache/huggingface/hub"}, nil,
		"Models download again, possibly several GB"},
	{"torch", "PyTorch Hub models", review, []string{".cache/torch"}, nil, "Models download again"},
	{"android-emulator", "Android emulators", review, []string{".android/avd"},
		re(`qemu-system|emulator64`), "Data inside the emulators is lost for good"},
	{"android-sdk", "Android SDK", review, []string{"Library/Android/sdk"},
		re(`Android Studio|qemu-system|/adb\b`), "Android projects stop building"},
	{"sdkman", "SDKMAN (Java, Gradle)", review, []string{".sdkman"},
		re(`\bjava\b`), "Java projects stop building; remove the SDKMAN lines from .zshrc"},
	{"maven", "Maven repository", review, []string{".m2/repository"},
		re(`\bjava\b`), "Downloaded again"},
	{"simulator", "iOS simulators", review, []string{"Library/Developer/CoreSimulator/Devices"},
		re(`Simulator\.app|CoreSimulatorService`), "Data inside the simulators is lost for good"},
	{"wallpaper", "macOS wallpaper videos", review, []string{as + "/com.apple.wallpaper/aerials/videos"},
		nil, "The active video downloads again"},
}

// inCatalog reports whether a home-relative path is one that sapu is meant to delete.
func inCatalog(rel string) bool {
	for _, i := range catalog {
		for _, p := range i.patterns {
			if ok, _ := path.Match(p, rel); ok {
				return true
			}
		}
	}
	return false
}

func knownID(id string) bool {
	for _, i := range catalog {
		if i.id == id {
			return true
		}
	}
	return false
}

type named struct{ name, path string }

// leftovers are only reported, and only when the app is no longer installed.
var leftovers = []named{
	{"Notion", as + "/Notion"}, {"Postman", as + "/Postman"}, {"Local", as + "/Local"},
	{"Slack", as + "/Slack"}, {"Discord", as + "/discord"}, {"zoom.us", as + "/zoom.us"},
	{"Android Studio", as + "/Google/AndroidStudio*"}, {"Windsurf", ".codeium/windsurf"},
	{"RapidMiner Studio", ".RapidMiner"}, {"CapCut", "Library/Containers/com.lemon.lvoverseas"},
	{"Football Manager 2024", as + "/Sports Interactive"},
}

// oftenBlocked are large folders that macOS privacy protection hides from terminal apps.
var oftenBlocked = []named{
	{"Trash", ".Trash"}, {"iPhone backups", as + "/MobileSync"},
	{"Photos", "Pictures/Photos Library.photoslibrary"}, {"Messages", "Library/Messages"},
	{"Mail", "Library/Mail"}, {"Chrome profiles", as + "/Google/Chrome"},
}
