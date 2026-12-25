# sapu

A macOS disk cleaner for developers, right in your terminal. It scans first and asks before deleting.

*Sapu* is Indonesian for "broom".

```
$ sapu
42.0 GB free of 228.3 GB

Safe to delete (sapu clean): 5.1 GB
     2.4 GB  chrome            Chrome cache             Logins and bookmarks are kept
     1.6 GB  uv                uv cache                 uv scripts download their packages once more
     1.1 GB  npm               npm cache                Next npm install is slower

Review first (sapu clean --only ID): 9.5 GB
     8.9 GB  android-emulator  Android emulators        Data inside the emulators is lost for good
     586 MB  playwright        Playwright browsers      Projects using it need: npx playwright install
```

The numbers above are only an example.

## Install

You need macOS and Python 3.9 or newer. The Python that ships with the Command Line Tools is enough (`xcode-select --install`). There are no other dependencies.

```bash
mkdir -p ~/.local/bin
curl -fsSL https://raw.githubusercontent.com/wafieabiyya/sapu/main/sapu -o ~/.local/bin/sapu
chmod +x ~/.local/bin/sapu
```

If you get `command not found`, add the folder to your `PATH` and open a new terminal:

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc
```

To update, run the `curl` command again. To uninstall, delete `~/.local/bin/sapu` and `~/.local/share/sapu`.

## Usage

| Command | What it does |
|---|---|
| `sapu` | Scan only, deletes nothing |
| `sapu clean --dry-run` | Show what would be deleted |
| `sapu clean` | Delete safe caches, after you confirm |
| `sapu clean --only ID,ID` | Delete specific items, including the ones to review |
| `sapu clean --exclude ID,ID` | Skip specific items |
| `sapu docker` | Show Docker usage; `--prune` deletes dangling images and the build cache |
| `sapu projects` | Report `node_modules`, virtualenvs and `vendor` folders, with each project's age |
| `sapu check` | Find active projects with missing dependencies |
| `sapu large` | Show the largest folders in your home |
| `sapu history` | Show free space before and after each cleanup |

First time? Start with `sapu`, then `sapu clean --dry-run`.

## Safety

- **It only deletes listed locations.** They are in `CATALOG` in the source, and there is no free-form path input.
- **It skips apps that are running**, such as the Chrome cache while Chrome is open.
- **Items that can lose data always need confirmation**, even with `--yes`.
- **Project dependencies are only reported.** An old-looking `node_modules` can be the only install of a project you still work on.
- **Docker volumes are never touched**, because they may hold databases.
- **Symlinks are not followed**, and `sudo` is refused.

## Limitations

- Deleting is permanent and does not go through the Trash.
- macOS blocks some folders, such as Trash, Photos and iPhone backups. `sapu` only names them. Check their size in System Settings > General > Storage.
- This is an early version, tried on very few Macs. If something looks wrong, please open an issue.

## Adding an item

Add an `Item` to `CATALOG` in the `sapu` file. Use the `safe` level only if the content is rebuilt automatically, and `review` for everything else. Then run the tests, which use a fake home and never touch your real data:

```bash
python3 test_sapu.py
```

## License

[MIT](LICENSE)
