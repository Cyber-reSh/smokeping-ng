"""Tests for the package source of the OPNsense plugin (packaging/opnsense/repo.py).

The file "signature" in a catalog has to pass two ways of checking it: pkg 1.19 (OPNsense 25.7) always cuts its
last byte, pkg 2.x (OPNsense 26.7) removes only a trailing null byte.
"""

import hashlib
import io
import json
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
import repo  # noqa: E402

from cryptography.exceptions import InvalidSignature  # noqa: E402
from cryptography.hazmat.primitives import hashes, serialization  # noqa: E402
from cryptography.hazmat.primitives.asymmetric import padding, rsa  # noqa: E402


def new_key(bits=2048):
    key = rsa.generate_private_key(public_exponent=65537, key_size=bits)
    pem = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                            serialization.NoEncryption())
    return key, pem


def verify_like_pkg(public_key, signature_file, content, pkg_major):
    if pkg_major == 1:
        signature = signature_file[:-1]
    else:
        signature = signature_file[:-1] if signature_file.endswith(b"\0") else signature_file
    hex_digest = hashlib.sha256(content).hexdigest().encode("ascii")
    try:
        public_key.verify(signature, hex_digest, padding.PKCS1v15(), hashes.SHA256())
    except InvalidSignature:
        return False
    return True


def read_tar(data):
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:xz") as tar:
        return {m.name: (tar.extractfile(m).read(), m.mode) for m in tar.getmembers()}


CONTENT = b'{"name":"os-spng-agent","version":"0.21.0"}\n'


class SignatureTest(unittest.TestCase):
    def test_signature_verifies_like_pkg_1_and_2(self):
        for bits in (2048, 4096):
            with self.subTest(bits=bits):
                key, pem = new_key(bits)
                signature = repo.sign(pem, CONTENT)
                self.assertEqual(len(signature), bits // 8 + 1)
                self.assertEqual(signature[-1:], b"\0")
                self.assertTrue(verify_like_pkg(key.public_key(), signature, CONTENT, 1))
                self.assertTrue(verify_like_pkg(key.public_key(), signature, CONTENT, 2))

    def test_without_null_byte_pkg_119_fails(self):
        key, pem = new_key()
        self.assertFalse(verify_like_pkg(key.public_key(), repo.sign(pem, CONTENT)[:-1], CONTENT, 1))

    def test_wrong_key_and_wrong_content_fail(self):
        key, pem = new_key()
        other, _ = new_key()
        signature = repo.sign(pem, CONTENT)
        for major in (1, 2):
            with self.subTest(pkg=major):
                self.assertFalse(verify_like_pkg(other.public_key(), signature, CONTENT, major))
                self.assertFalse(verify_like_pkg(key.public_key(), signature, CONTENT + b"x", major))

    def test_catalog_holds_signature_and_file(self):
        key, pem = new_key()
        files = read_tar(repo.catalog("packagesite.yaml", CONTENT, pem, 0))
        self.assertEqual(list(files), ["signature", "packagesite.yaml"])
        self.assertEqual(files["packagesite.yaml"][0], CONTENT)
        self.assertTrue(verify_like_pkg(key.public_key(), files["signature"][0], CONTENT, 2))

    def test_unsigned_catalog_has_only_the_file(self):
        self.assertEqual(list(read_tar(repo.catalog("data", CONTENT, None, 0))), ["data"])


class PackageTest(unittest.TestCase):
    def manifest(self):
        return {"name": "os-test", "version": "1.2.3", "prefix": "/usr/local", "scripts": {"post-install": "true"}}

    def test_package_has_manifests_files_and_modes(self):
        files = {"bin/tool": (b"#!/bin/sh\n", 0o755), "etc/a.conf": (b"a = 1\n", 0o644)}
        compact, data = repo.build_package(files, self.manifest(), 1700000000)
        tar = read_tar(data)
        self.assertEqual(list(tar)[:2], ["+COMPACT_MANIFEST", "+MANIFEST"])
        self.assertEqual(tar["/usr/local/bin/tool"][1], 0o755)
        full = json.loads(tar["+MANIFEST"][0])
        self.assertEqual(full["files"]["/usr/local/bin/tool"]["perm"], "0755")
        self.assertEqual(full["files"]["/usr/local/etc/a.conf"]["perm"], "0644")
        self.assertEqual(full["files"]["/usr/local/etc/a.conf"]["sum"], "1$" + hashlib.sha256(b"a = 1\n").hexdigest())
        self.assertEqual(full["flatsize"], len(b"#!/bin/sh\n") + len(b"a = 1\n"))
        self.assertNotIn("files", compact)
        self.assertNotIn("scripts", compact)
        self.assertEqual(json.loads(tar["+COMPACT_MANIFEST"][0]), compact)


class RepoTest(unittest.TestCase):
    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.dir)
        _, self.data = repo.build_package({"bin/tool": (b"x", 0o755)},
                                          {"name": "os-test", "version": "1.2.3", "prefix": "/usr/local"}, 0)
        self.compact = {"name": "os-test", "version": "1.2.3"}

    def write(self, key_pem, **kw):
        args = dict(name="spng", url="https://example.org/opnsense", priority=5, package="os-test", mtime=0)
        args.update(kw)
        repo.write_repo(self.dir, [("os-test-1.2.3.pkg", self.compact, self.data)], key_pem, **args)

    def test_write_repo_unsigned_has_no_pubkey_and_conf_without_signature(self):
        self.write(None)
        self.assertTrue((self.dir / "All" / "os-test-1.2.3.pkg").exists())
        self.assertFalse((self.dir / "spng.pub").exists())
        self.assertFalse((self.dir / "setup.sh").exists())
        self.assertNotIn("signature_type", (self.dir / "spng.conf").read_text())
        self.assertEqual(list(read_tar((self.dir / "packagesite.pkg").read_bytes())), ["packagesite.yaml"])

    def test_write_repo_signed(self):
        key, pem = new_key()
        self.write(pem)
        site = read_tar((self.dir / "packagesite.pkg").read_bytes())
        entry = json.loads(site["packagesite.yaml"][0].decode().splitlines()[0])
        self.assertEqual(entry["sum"], hashlib.sha256(self.data).hexdigest())
        self.assertEqual(entry["path"], "All/os-test-1.2.3.pkg")
        self.assertEqual(entry["pkgsize"], len(self.data))
        self.assertTrue(verify_like_pkg(key.public_key(), site["signature"][0], site["packagesite.yaml"][0], 1))
        data = read_tar((self.dir / "data.pkg").read_bytes())
        self.assertEqual(json.loads(data["data"][0])["packages"][0]["name"], "os-test")
        self.assertIn('signature_type: "pubkey"', (self.dir / "spng.conf").read_text())
        self.assertEqual((self.dir / "spng.pub").read_bytes(), repo.public_key(pem))
        self.assertEqual((self.dir / "meta.conf").read_text(), repo.META)

    def test_repo_conf_uses_other_values(self):
        conf = repo.repo_conf("testrepo", "https://other.example/x", 7, True)
        self.assertIn('testrepo: {', conf)
        self.assertIn('url: "https://other.example/x"', conf)
        self.assertIn("priority: 7", conf)
        self.assertIn('pubkey: "/usr/local/etc/pkg/keys/testrepo.pub"', conf)

    def test_setup_script_carries_key_url_and_package(self):
        _, pem = new_key()
        script = repo.setup_script("testrepo", "https://other.example/x", "os-other", repo.public_key(pem), 9)
        for part in ("https://other.example/x", "testrepo", "os-other", "BEGIN PUBLIC KEY", "priority: 9",
                     "System > Firmware > Plugins", 'grep -qi "invalid signature\\|verification failure"'):
            self.assertIn(part, script)
        if shutil.which("sh"):
            path = self.dir / "setup.sh"
            path.write_text(script, newline="\n")
            result = subprocess.run(["sh", "-n", str(path)], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_signed_repo_writes_setup_script(self):
        _, pem = new_key()
        self.write(pem, package="os-test")
        self.assertIn("os-test", (self.dir / "setup.sh").read_text())


if __name__ == "__main__":
    unittest.main()
