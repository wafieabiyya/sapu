"""Uji sapu di home tiruan. Tidak menyentuh home asli. Jalankan: python3 test_sapu.py"""
import contextlib, importlib.machinery, importlib.util, io, os, subprocess, tempfile, time, unittest
from pathlib import Path
from unittest import mock

BERKAS = str(Path(__file__).with_name("sapu"))
muat = importlib.machinery.SourceFileLoader("sapu", BERKAS)
sapu = importlib.util.module_from_spec(importlib.util.spec_from_loader("sapu", muat))
muat.exec_module(sapu)


class Uji(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name).resolve() / "home"
        self.home.mkdir()
        self.proses = []
        for p in (mock.patch.object(sapu, "HOME", self.home),
                  mock.patch.object(sapu, "proses_berjalan", lambda: self.proses)):
            p.start()
            self.addCleanup(p.stop)
        self.addCleanup(self.tmp.cleanup)

    def isi(self, rel, kb=2048):
        f = self.home / rel / "data.bin"
        f.parent.mkdir(parents=True, exist_ok=True)
        f.write_bytes(os.urandom(kb * 1024))
        return f.parent

    def jalan(self, *arg, jawab=None):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            if jawab is None:
                kode = sapu.main(list(arg))
            else:
                with mock.patch("sys.stdin") as i, mock.patch("builtins.input", return_value=jawab):
                    i.isatty.return_value = True
                    kode = sapu.main(list(arg))
        return kode, out.getvalue()

    def test_hanya_level_aman_yang_dihapus(self):
        npm, avd = self.isi(".npm/_cacache"), self.isi(".android/avd")
        npx = self.isi(".npm/_npx")
        self.assertEqual(self.jalan("bersih", "--ya")[0], 0)
        self.assertFalse(npm.exists())
        self.assertTrue(avd.exists() and npx.exists())

    def test_folder_satu_tingkat_di_katalog(self):
        dart = self.isi(".dartServer")
        self.jalan("bersih", "--ya")
        self.assertFalse(dart.exists())

    def test_tinjau_butuh_konfirmasi_walau_pakai_ya(self):
        avd = self.isi(".android/avd")
        self.jalan("bersih", "--pilih", "android-emulator", "--ya", jawab="tidak")
        self.assertTrue(avd.exists())
        self.jalan("bersih", "--pilih", "android-emulator", jawab="ya")
        self.assertFalse(avd.exists())

    def test_simulasi_dan_batal_tidak_menghapus(self):
        npm = self.isi(".npm/_cacache")
        self.jalan("bersih", "--simulasi", "--ya")
        self.jalan("bersih", jawab="")
        self.assertTrue(npm.exists())

    def test_tanpa_terminal_menolak(self):
        npm = self.isi(".npm/_cacache")
        with mock.patch("sys.stdin") as i:
            i.isatty.return_value = False
            self.assertEqual(self.jalan("bersih")[0], 1)
        self.assertTrue(npm.exists())

    def test_aplikasi_berjalan_dilewati(self):
        c = self.isi("Library/Caches/Google/Chrome")
        self.proses = ["12 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome"]
        self.jalan("bersih", "--ya")
        self.assertTrue(c.exists())

    def test_daftar_proses_gagal_dianggap_dipakai(self):
        c = self.isi("Library/Caches/Google/Chrome")
        self.proses = None
        self.jalan("bersih", "--ya")
        self.assertTrue(c.exists())

    def test_symlink_tidak_diikuti(self):
        penting = self.isi("Documents/penting")
        (self.home / ".npm").mkdir()
        (self.home / ".npm/_cacache").symlink_to(penting)          # target langsung
        (self.home / ".cache").symlink_to(self.home / "Documents")  # induk symlink
        (self.home / "Documents/uv").symlink_to(penting)
        self.isi("Documents/torch")
        self.jalan("bersih", "--ya")
        self.jalan("bersih", "--pilih", "torch", jawab="ya")
        self.assertTrue((penting / "data.bin").exists())
        self.assertTrue((self.home / "Documents/torch/data.bin").exists())

    def test_symlink_di_dalam_cache_tidak_diikuti(self):
        penting, npm = self.isi("Documents/penting"), self.isi(".npm/_cacache")
        (npm / "tautan").symlink_to(penting)
        self.jalan("bersih", "--ya")
        self.assertFalse(npm.exists())
        self.assertTrue((penting / "data.bin").exists())

    def test_data_aplikasi_tidak_ikut_cache(self):
        a = f"{sapu.AS}/Postman/Partitions/abc"
        cache, idb = self.isi(f"{a}/Cache"), self.isi(f"{a}/IndexedDB")
        hist = self.isi(f"{sapu.AS}/Code/User/History")
        self.jalan("bersih", "--ya")
        self.assertFalse(cache.exists())
        self.assertTrue(idb.exists() and hist.exists())

    def test_kecuali_dan_id_salah(self):
        npm, uv = self.isi(".npm/_cacache"), self.isi(".cache/uv")
        self.assertEqual(self.jalan("bersih", "--pilih", "ngawur", "--ya")[0], 2)
        self.jalan("bersih", "--ya", "--kecuali", "npm")
        self.assertTrue(npm.exists())
        self.assertFalse(uv.exists())

    def test_menolak_sudo(self):
        npm = self.isi(".npm/_cacache")
        with mock.patch.object(sapu.os, "geteuid", return_value=0):
            self.assertEqual(self.jalan("bersih", "--ya")[0], 2)
        self.assertTrue(npm.exists())

    def test_riwayat_before_after(self):
        self.isi(".npm/_cacache")
        self.jalan("bersih", "--ya")
        self.assertIn("npm", self.jalan("riwayat")[1])

    def test_docker_tidak_menyentuh_volume(self):
        panggil = []
        def palsu(p, batas=60):
            panggil.append(" ".join(p))
            return 0, "", ""
        with mock.patch.object(sapu, "jalankan", palsu), mock.patch("time.sleep"), \
                mock.patch.object(sapu.shutil, "which", return_value="docker"):
            self.jalan("docker", "--bersihkan", "--ya")
        self.assertIn("docker builder prune -af", panggil)
        self.assertFalse([p for p in panggil if "volume" in p or "system prune" in p])

    def git(self, d, *a):
        subprocess.run(["git", "-C", str(d), "-c", "user.name=t", "-c", "user.email=t@t", *a],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def test_proyek_menandai_instalasi_yang_masih_dibutuhkan(self):
        r = self.home / "Work/app"
        r.mkdir(parents=True)
        self.git(r, "init")
        (r / "package.json").write_text('{"dependencies":{"x":"1"}}')
        (r / "package-lock.json").write_text("{}")
        self.git(r, "add", "package.json", "package-lock.json")
        self.git(r, "commit", "-m", "a")
        self.git(r, "worktree", "add", str(self.home / "Work/wt"))
        nm = self.isi("Work/wt/node_modules", kb=60000)
        self.isi("Work/wt/node_modules/x", kb=1)
        (r / "node_modules").symlink_to(nm)
        out = self.jalan("proyek")[1]
        self.assertIn("AKTIF", out)
        self.assertIn("dipakai juga oleh 1 folder", out)
        self.assertIn("satu-satunya instalasi", out)
        self.assertEqual(self.jalan("cek")[0], 0)
        sapu.shutil.rmtree(nm)
        kode, out = self.jalan("cek")
        self.assertEqual(kode, 1)
        self.assertIn("tautan putus", out)
        self.assertIn("dependency belum diinstal: ~/Work/wt", out)

    def test_cek_tidak_tertipu_node_modules_di_akar_repo(self):
        r = self.home / "Work/mono"
        (r / "frontend").mkdir(parents=True)
        self.git(r, "init")
        (r / "frontend/package.json").write_text('{"dependencies":{"next":"1"}}')
        (r / "frontend/package-lock.json").write_text("{}")
        self.git(r, "add", ".")
        self.git(r, "commit", "-m", "a")
        self.isi("Work/mono/node_modules/husky", kb=1)
        self.assertIn("dependency belum diinstal: ~/Work/mono/frontend", self.jalan("cek")[1])


if __name__ == "__main__":
    unittest.main()
