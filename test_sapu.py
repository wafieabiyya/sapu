"""Tests for sapu, run in a fake home. Your real home is never touched: python3 test_sapu.py"""
import contextlib
import importlib.machinery
import importlib.util
import io
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

loader = importlib.machinery.SourceFileLoader("sapu", str(Path(__file__).with_name("sapu")))
sapu = importlib.util.module_from_spec(importlib.util.spec_from_loader("sapu", loader))
loader.exec_module(sapu)


class SapuTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name).resolve() / "home"
        self.home.mkdir()
        self.processes = []
        for p in (mock.patch.object(sapu, "HOME", self.home),
                  mock.patch.object(sapu, "running_processes", lambda: self.processes)):
            p.start()
            self.addCleanup(p.stop)

    def fill(self, rel, kb=2048):
        f = self.home / rel / "data.bin"
        f.parent.mkdir(parents=True, exist_ok=True)
        f.write_bytes(os.urandom(kb * 1024))
        return f.parent

    def cli(self, *args, answer=None):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            if answer is None:
                code = sapu.main(list(args))
            else:
                with mock.patch("sys.stdin") as i, mock.patch("builtins.input", return_value=answer):
                    i.isatty.return_value = True
                    code = sapu.main(list(args))
        return code, out.getvalue()

    def git(self, d, *args):
        subprocess.run(["git", "-C", str(d), "-c", "user.name=t", "-c", "user.email=t@t", *args],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def test_only_safe_items_are_deleted(self):
        npm, avd = self.fill(".npm/_cacache"), self.fill(".android/avd")
        npx = self.fill(".npm/_npx")
        self.assertEqual(self.cli("clean", "--yes")[0], 0)
        self.assertFalse(npm.exists())
        self.assertTrue(avd.exists() and npx.exists())

    def test_top_level_catalog_folder(self):
        dart = self.fill(".dartServer")
        self.cli("clean", "--yes")
        self.assertFalse(dart.exists())

    def test_review_items_need_confirmation_even_with_yes(self):
        avd = self.fill(".android/avd")
        self.cli("clean", "--only", "android-emulator", "--yes", answer="no")
        self.assertTrue(avd.exists())
        self.cli("clean", "--only", "android-emulator", answer="yes")
        self.assertFalse(avd.exists())

    def test_dry_run_and_cancel_delete_nothing(self):
        npm = self.fill(".npm/_cacache")
        self.cli("clean", "--dry-run", "--yes")
        self.cli("clean", answer="")
        self.assertTrue(npm.exists())

    def test_refuses_without_a_terminal(self):
        npm = self.fill(".npm/_cacache")
        with mock.patch("sys.stdin") as i:
            i.isatty.return_value = False
            self.assertEqual(self.cli("clean")[0], 1)
        self.assertTrue(npm.exists())

    def test_running_app_is_skipped(self):
        chrome = self.fill("Library/Caches/Google/Chrome")
        self.processes = ["12 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome"]
        self.cli("clean", "--yes")
        self.assertTrue(chrome.exists())

    def test_unreadable_process_list_counts_as_in_use(self):
        chrome = self.fill("Library/Caches/Google/Chrome")
        self.processes = None
        self.cli("clean", "--yes")
        self.assertTrue(chrome.exists())

    def test_symlinked_targets_are_not_followed(self):
        keep = self.fill("Documents/keep")
        (self.home / ".npm").mkdir()
        (self.home / ".npm/_cacache").symlink_to(keep)              # the target is a symlink
        (self.home / ".cache").symlink_to(self.home / "Documents")  # its parent is a symlink
        (self.home / "Documents/uv").symlink_to(keep)
        self.fill("Documents/torch")
        self.cli("clean", "--yes")
        self.cli("clean", "--only", "torch", answer="yes")
        self.assertTrue((keep / "data.bin").exists())
        self.assertTrue((self.home / "Documents/torch/data.bin").exists())

    def test_symlinks_inside_a_cache_are_not_followed(self):
        keep, npm = self.fill("Documents/keep"), self.fill(".npm/_cacache")
        (npm / "link").symlink_to(keep)
        self.cli("clean", "--yes")
        self.assertFalse(npm.exists())
        self.assertTrue((keep / "data.bin").exists())

    def test_app_data_next_to_a_cache_is_kept(self):
        base = f"{sapu.AS}/Postman/Partitions/abc"
        cache, data = self.fill(f"{base}/Cache"), self.fill(f"{base}/IndexedDB")
        history = self.fill(f"{sapu.AS}/Code/User/History")
        self.cli("clean", "--yes")
        self.assertFalse(cache.exists())
        self.assertTrue(data.exists() and history.exists())

    def test_exclude_and_unknown_id(self):
        npm, uv = self.fill(".npm/_cacache"), self.fill(".cache/uv")
        self.assertEqual(self.cli("clean", "--only", "nope", "--yes")[0], 2)
        self.cli("clean", "--yes", "--exclude", "npm")
        self.assertTrue(npm.exists())
        self.assertFalse(uv.exists())

    def test_refuses_sudo(self):
        npm = self.fill(".npm/_cacache")
        with mock.patch.object(sapu.os, "geteuid", return_value=0):
            self.assertEqual(self.cli("clean", "--yes")[0], 2)
        self.assertTrue(npm.exists())

    def test_history_records_a_cleanup(self):
        self.fill(".npm/_cacache")
        self.cli("clean", "--yes")
        self.assertIn("npm", self.cli("history")[1])

    def test_docker_prune_never_touches_volumes(self):
        calls = []

        def fake(command, timeout=60):
            calls.append(" ".join(command))
            return 0, "unix:///var/run/docker.sock" if "context" in command else "", ""
        with mock.patch.object(sapu, "run", fake), mock.patch("time.sleep"), \
                mock.patch.dict(os.environ), \
                mock.patch.object(sapu.shutil, "which", return_value="docker"):
            os.environ.pop("DOCKER_HOST", None)
            self.cli("docker", "--prune", "--yes")
            self.assertIn("docker builder prune -af", calls)
            self.assertFalse([c for c in calls if "volume" in c or "system prune" in c])
            calls.clear()
            os.environ["DOCKER_HOST"] = "ssh://root@production"
            self.assertEqual(self.cli("docker", "--prune", "--yes")[0], 2)
            self.assertEqual(calls, [])

    def test_projects_flags_installs_that_are_still_needed(self):
        repo = self.home / "Work/app"
        repo.mkdir(parents=True)
        self.git(repo, "init")
        (repo / "package.json").write_text('{"dependencies":{"x":"1"}}')
        (repo / "package-lock.json").write_text("{}")
        self.git(repo, "add", "package.json", "package-lock.json")
        self.git(repo, "commit", "-m", "a")
        self.git(repo, "worktree", "add", str(self.home / "Work/wt"))
        modules = self.fill("Work/wt/node_modules", kb=60000)
        self.fill("Work/wt/node_modules/x", kb=1)
        (repo / "node_modules").symlink_to(modules)
        out = self.cli("projects")[1]
        for text in ("ACTIVE", "also used by 1 other folder", "only install"):
            self.assertIn(text, out)
        self.assertEqual(self.cli("check")[0], 0)
        sapu.shutil.rmtree(modules)
        code, out = self.cli("check")
        self.assertEqual(code, 1)
        self.assertIn("broken link", out)
        self.assertIn("dependencies not installed: ~/Work/wt", out)

    def test_check_is_not_fooled_by_node_modules_at_the_repo_root(self):
        repo = self.home / "Work/mono"
        (repo / "frontend").mkdir(parents=True)
        self.git(repo, "init")
        (repo / "frontend/package.json").write_text('{"dependencies":{"next":"1"}}')
        (repo / "frontend/package-lock.json").write_text("{}")
        self.git(repo, "add", ".")
        self.git(repo, "commit", "-m", "a")
        self.fill("Work/mono/node_modules/husky", kb=1)
        self.assertIn("dependencies not installed: ~/Work/mono/frontend", self.cli("check")[1])

    def test_a_file_next_to_the_script_cannot_hijack_it(self):
        script = self.home / "sapu"
        shutil.copy(Path(__file__).with_name("sapu"), script)
        (self.home / "argparse.py").write_text("print('HIJACKED'); raise SystemExit")
        env = {**os.environ, "PYTHONPATH": str(self.home)}
        out = subprocess.run([str(script), "--version"], stdout=subprocess.PIPE, cwd=self.home,
                             env=env, universal_newlines=True).stdout
        self.assertEqual(out.strip(), f"sapu {sapu.VERSION}")

    def test_scanning_a_project_never_runs_git(self):
        repo = self.home / "Work/evil"
        repo.mkdir(parents=True)
        self.git(repo, "init")
        self.git(repo, "commit", "--allow-empty", "-m", "a")
        self.fill("Work/evil/node_modules", kb=1)
        started = []
        real = subprocess.run
        with mock.patch.object(sapu.subprocess, "run",
                               lambda c, **k: started.append(c[0]) or real(c, **k)):
            self.assertIn("Checked 1 repos", self.cli("check")[1])
            self.cli("projects")
        self.assertLessEqual(set(started), {"/usr/bin/du"})

    def test_escape_codes_in_names_are_not_printed(self):
        self.fill("bad\x1b[31mname")
        out = self.cli("large")[1]
        self.assertIn("bad?[31mname", out)
        self.assertNotIn("\x1b", out)

    def test_mounted_disks_are_refused(self):
        npm = self.fill(".npm/_cacache")
        real = sapu.run
        for listing in (f"/dev/disk9 on {npm}/disk (apfs, local)\n", ""):  # mounted, unreadable
            with mock.patch.object(sapu, "run", lambda c, timeout=60:
                                   (0, listing, "") if c == ["/sbin/mount"] else real(c, timeout)):
                self.assertEqual(self.cli("clean", "--yes")[0], 1)
            self.assertTrue((npm / "data.bin").exists())

    def test_refuses_a_home_owned_by_someone_else(self):
        with mock.patch.object(sapu, "HOME", Path("/")):
            self.assertEqual(self.cli("clean", "--yes")[0], 2)

    def test_special_files_do_not_hang_the_scan(self):
        repo = self.home / "Work/odd"
        repo.mkdir(parents=True)
        os.mkfifo(repo / ".git")
        os.mkfifo(repo / "package.json")
        self.assertEqual(self.cli("check")[0], 0)


if __name__ == "__main__":
    unittest.main()
