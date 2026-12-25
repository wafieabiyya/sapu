# sapu

A macOS disk cleaner for developers, right in your terminal. It scans first and asks before deleting.

*Sapu* is Indonesian for "broom".

```
 sapu  42.0 GB free of 228.3 GB

 Safe to delete
 > [x] Chrome cache               2.4 GB
   [x] uv cache                   1.6 GB
   [x] npm cache                  1.1 GB
    -  VS Code cache              310 MB  in use right now

 Review first
   [ ] Android emulators          8.9 GB
   [ ] Playwright browsers        586 MB

 Logins and bookmarks are kept
 ~/Library/Caches/Google/Chrome

 Selected: 3 items, 5.1 GB
 ↑↓ move  space select  a all safe  n none  enter delete  r rescan  q quit
```

The numbers above are only an example.

## Install

With [Homebrew](https://brew.sh):

```bash
brew install wafieabiyya/tap/sapu
```

Then run `sapu`. Update with `brew upgrade sapu`, remove with `brew uninstall sapu`.

You need macOS 12 or newer, on Apple silicon or Intel. Nothing else has to be installed.

<details>
<summary>Without Homebrew</summary>

With Go: `go install github.com/wafieabiyya/sapu@latest`

Or download the archive for your Mac from the [latest release](https://github.com/wafieabiyya/sapu/releases/latest), unpack it, and put `sapu` in a folder on your `PATH`. Use `arm64` for Apple silicon and `amd64` for Intel.

</details>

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

- **It only deletes listed locations.** They are in [`catalog.go`](catalog.go), and there is no free-form path input.
- **It skips apps that are running**, such as the Chrome cache while Chrome is open. It checks again right before deleting.
- **Items that can lose data are never selected for you**, and you have to type `yes` to delete them.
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

The tests use a fake home and never touch your real data. To add something to clean, add an `item` to `catalog.go`. Use the `safe` level only if the content is rebuilt automatically, and `review` for everything else.

## License

[MIT](LICENSE)
