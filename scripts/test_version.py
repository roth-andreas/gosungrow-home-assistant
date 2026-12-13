import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from version import Version, version


class VersionTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.manifest = self.root / "addon/gosungrow/config.yaml"
        self.defaults = self.root / "defaults/const.go"
        for file in (self.manifest, self.defaults):
            file.parent.mkdir(parents=True)
        self.manifest.write_bytes(b"name: App\r\nversion: 3.4.2 # keep\r\nslug: gosungrow\r\n")
        self.defaults.write_bytes(b'const (\n\tBinaryVersion = "3.4.2" // keep\n)\n')

    def snapshot(self):
        return self.manifest.read_bytes(), self.defaults.read_bytes()

    def reject(self, *args):
        before = self.snapshot()
        with self.assertRaises(ValueError):
            version(self.root, *args)
        self.assertEqual(self.snapshot(), before)

    @patch("subprocess.run")
    def test_local_cycle(self, run):
        manifest, defaults = self.snapshot()
        self.assertEqual(version(self.root), Version("3.4.2"))
        self.assertEqual(self.snapshot(), (manifest, defaults))
        version(self.root, "start", "3.5.0")
        binary = defaults.replace(b"3.4.2", b"3.5.0")
        for revision in range(1, 101):
            if revision > 1:
                version(self.root, "dev")
            package = f"3.5.0-dev.{revision}"
            self.assertEqual(version(self.root).package, package)
            self.assertEqual(self.snapshot(), (manifest.replace(b"3.4.2", package.encode()), binary))
        version(self.root, "stable")
        self.assertEqual(self.snapshot(), (manifest.replace(b"3.4.2", b"3.5.0"), binary))
        run.assert_not_called()

    def test_quoted_manifest(self):
        for quote in ("'", '"', ""):
            with self.subTest(quote=quote):
                line = f"version: {quote}3.4.2-dev.9{quote} # note\n"
                self.manifest.write_bytes(line.encode())
                version(self.root, "dev")
                self.assertEqual(self.manifest.read_bytes(), line.replace(".9", ".10").encode())

    def test_numeric_product_order_and_reset(self):
        version(self.root, "start", "3.9.9")
        version(self.root, "dev")
        self.assertEqual(version(self.root, "start", "3.10.0").package, "3.10.0-dev.1")
        self.reject("start", "3.9.10")

    def test_invalid_transitions(self):
        self.reject("dev")
        self.reject("stable")
        for target in ("3.4.2", "3.4.1", "3.5", "3.05.0", "3.5.0-dev.1", "v4.0.0"):
            with self.subTest(target=target):
                self.reject("start", target)

    def test_invalid_existing_versions_never_write(self):
        for package in ("3.4.21", "3.4.2-dev", "3.4.2-dev.0", "3.4.2-dev.01",
                        "3.4.2-1", "3.4.2-beta.1", "3.5.0-dev.1", '"3.4.2',
                        "3.4.2-dev.1\nversion: 3.4.2-dev.2"):
            with self.subTest(package=package):
                self.manifest.write_text(f"version: {package}\n")
                for command in (("dev",), ("stable",), ("start", "4.0.0")):
                    self.reject(*command)
