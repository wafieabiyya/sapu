# sapu

A macOS disk cleaner, right in your terminal. It finds the caches of your apps, shows how big they are, and asks before deleting anything.

*Sapu* is Indonesian for "broom".

```
 sapu  42.0 GB free of 228.3 GB

 Safe to delete
 > [x] Chrome cache               2.4 GB
   [x] VS Code cache              480 MB
    -  Slack cache                310 MB  in use right now
    -  Safari cache            no access  needs Full Disk Access

 Review first
   [ ] macOS wallpaper videos     3.9 GB
   [ ] Spotify cache              1.1 GB
   [ ] Telegram cache             640 MB

 Logins and bookmarks are kept
 ~/Library/Caches/Google/Chrome

 Selected: 2 items, 2.9 GB
 ↑↓ move  space select  a all safe  n none  enter delete  r rescan  q quit
```

The numbers above are only an example.

## Install

Paste this in your terminal:

```bash
curl -fsSL https://raw.githubusercontent.com/wafieabiyya/sapu/main/install.sh | sh
```

Then run `sapu`. Run the same line again to update. To remove it, delete `~/.local/bin/sapu` and `~/.local/share/sapu`.

You need macOS 12 or newer, on Apple silicon or Intel. Nothing else has to be installed. The [installer](install.sh) is short: it downloads the latest release, checks its checksum, and puts one file in `~/.local/bin`. It never uses `sudo`.

With Go you can also run `go install github.com/wafieabiyya/sapu@latest`.

## What it finds

- **Safe to delete:** caches of well-known apps and developer tools, such as Chrome, Safari, Firefox, Slack, VS Code, npm and Xcode. The apps rebuild them, so they are selected for you.
- **Review first:** caches of every other app on your Mac, found automatically. They are usually rebuilt too, but a few apps keep things there that you would miss, such as offline songs. Nothing here is ever selected for you.
- **Report only** (in `sapu scan`): data left behind by some removed apps, and old installers in Downloads.

macOS keeps some folders private, such as Safari's. If an item says **no access**, open System Settings > Privacy & Security > Full Disk Access, turn it on for your terminal app, and open a new window. macOS may also ask whether your terminal may access data from other apps. If you say no, `sapu` just skips those.

## Usage

| Command | What it does |
|---|---|
| `sapu` | Open the menu: pick items, confirm, delete |
| `sapu scan` | Scan only, deletes nothing; `--json` for scripts |
| `sapu clean --dry-run` | Show what would be deleted |
| `sapu clean` | Delete safe caches, after you confirm |
| `sapu clean --only ID,ID` | Delete specific items, including the ones to review |
| `sapu clean --exclude ID,ID` | Skip specific items |
| `sapu docker` | Show Docker usage; `--prune` deletes dangling images and the build cache |
| `sapu projects` | Report `node_modules`, virtualenvs and `vendor` folders, with each project's age |
| `sapu check` | Find active projects with missing dependencies |
| `sapu large` | Show the largest folders in your home |
| `sapu history` | Show free space before and after each cleanup |

First time? Start with `sapu scan`, which cannot delete anything.

## Safety

- **It only deletes caches and the items in its catalog.** The places are fixed in [`catalog.go`](catalog.go) and [`detect.go`](detect.go), and there is no free-form path input. Caches of macOS itself are never touched.
- **It skips apps that are running**, such as the Chrome cache while Chrome is open. It checks again right before deleting.
- **Items to review are never selected for you**, and you have to type `yes` to delete them.
- **Project dependencies are only reported.** An old-looking `node_modules` can be the only install of a project you still work on.
- **Docker volumes are never touched**, because they may hold databases.
- **Symlinks and mounted disks are refused**, and so is `sudo`.

## Security

- **No network access, no telemetry.** The tool never sends anything anywhere.
- **Scanning a project never runs its code.** `sapu` reads Git and `package.json` files directly instead of calling `git` or `npm`.
- **`sapu docker` only works with Docker on this Mac.** If your Docker points to a remote server, it stops.
- **Releases are built by GitHub Actions**, from the public source, not on someone's laptop. You can verify a downloaded archive with `gh attestation verify FILE --repo wafieabiyya/sapu`.

`sapu` has had no independent security audit. If you find a problem, please open an issue.

## Limitations

- Deleting is permanent and does not go through the Trash.
- macOS blocks some folders, such as Trash, Photos and iPhone backups. `sapu scan` only names them. Check their size in System Settings > General > Storage.
- This is an early version, tried on very few Macs. If something looks wrong, please open an issue.

## Development

It is written in Go with [Bubble Tea](https://github.com/charmbracelet/bubbletea).

```bash
go run .
go test ./...
```

The tests use a fake home and never touch your real data. Caches of new apps are found without any change. To move an app to "Safe to delete", or to add something that is not a normal cache, add an `item` to `catalog.go`. Use the `safe` level only if the content is rebuilt automatically, and `review` for everything else.

## License

[MIT](LICENSE)
