"""Assembling the package os-spng-agent from the plugin files, the settings and the program file."""

import base64
import io
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

from plugin_helpers import ROOT

import build  # noqa: E402
import repo  # noqa: E402

from cryptography.hazmat.primitives import serialization  # noqa: E402
from cryptography.hazmat.primitives.asymmetric import rsa  # noqa: E402

BINARY = b"\x7fELF fake spng"


def conf(tmp, text):
    path = Path(tmp) / "plugin.conf"
    path.write_text(text, encoding="utf-8")
    return path


class SettingsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp)

    def test_defaults_are_valid(self):
        values = build.read_settings(None)
        self.assertEqual(values["PACKAGE_NAME"], "os-spng-agent")
        self.assertEqual(set(values), set(build.SETTINGS))
        for name, (default, rule, help_text) in build.SETTINGS.items():
            with self.subTest(name=name):
                build.check_value(name, default)
                self.assertTrue(help_text)

    def test_file_overrides_and_comments(self):
        values = build.read_settings(conf(self.tmp, "# comment\n\nLOG_LINES = 7\nSYSLOG_TAG=probe # tag\n"))
        self.assertEqual(values["LOG_LINES"], "7")
        self.assertEqual(values["SYSLOG_TAG"], "probe")

    def test_unknown_name_is_refused(self):
        with self.assertRaises(build.SettingsError) as ctx:
            build.read_settings(conf(self.tmp, "COLOUR=blue\n"))
        self.assertIn("COLOUR", str(ctx.exception))

    def test_value_outside_range_names_rule_and_help(self):
        with self.assertRaises(build.SettingsError) as ctx:
            build.read_settings(conf(self.tmp, "LOG_LINES=0\n"))
        message = str(ctx.exception)
        self.assertIn("LOG_LINES", message)
        self.assertIn("1 to 1000", message)
        self.assertIn(build.SETTINGS["LOG_LINES"][2], message)

    def test_bad_pattern_is_refused(self):
        for line in ("PATH_CONFIG=relative/agent.conf", "REPO_URL=http://x.example", "REPO_URL=https://x.example/",
                     "PACKAGE_NAME=spng"):
            with self.subTest(line=line), self.assertRaises(build.SettingsError):
                build.read_settings(conf(self.tmp, line + "\n"))

    def test_line_without_equals_is_refused(self):
        with self.assertRaises(build.SettingsError) as ctx:
            build.read_settings(conf(self.tmp, "LOG_LINES 7\n"))
        self.assertIn("Line 1", str(ctx.exception))

    def test_unfilled_placeholder_names_the_file(self):
        with self.assertRaises(build.SettingsError) as ctx:
            build.fill("a @@NOPE@@ b", build.read_settings(None), "etc/x.conf")
        self.assertIn("etc/x.conf", str(ctx.exception))
        self.assertIn("NOPE", str(ctx.exception))


class PackageTest(unittest.TestCase):
    def test_package_holds_plugin_binary_and_no_placeholder(self):
        files = build.collect(build.read_settings(None), BINARY)
        self.assertEqual(files["bin/spng"], (BINARY, 0o755))
        self.assertEqual(files["etc/rc.d/spng_agent"][1], 0o755)
        self.assertEqual(files["opnsense/scripts/spngagent/agent.py"][1], 0o755)
        self.assertIn("opnsense/mvc/app/views/OPNsense/SpngAgent/index.volt", files)
        for rel, (content, _) in files.items():
            if rel != "bin/spng":
                with self.subTest(file=rel):
                    self.assertNotIn(b"@@", content)
                    self.assertNotIn("@@", rel)

    def test_other_values_land_in_the_package(self):
        tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, tmp)
        values = build.read_settings(conf(tmp, "PATH_CONFIG=/opt/x/agent.conf\nSYSLOG_TAG=probe\nLOG_LINES=7\n"
                                               "SERVICE_NAME=probe_agent\n"))
        files = build.collect(values, BINARY)
        text = {rel: content.decode("utf-8", "replace") for rel, (content, _) in files.items()}
        self.assertIn("etc/rc.d/probe_agent", text)
        self.assertIn("/opt/x/agent.conf", text["etc/rc.d/probe_agent"])
        self.assertIn("-T probe ", text["etc/rc.d/probe_agent"])
        self.assertIn("agent.conf:/opt/x/agent.conf", text["opnsense/service/templates/OPNsense/SpngAgent/+TARGETS"])
        self.assertIn('program("probe")', text["opnsense/service/templates/OPNsense/Syslog/local/spngagent.conf"])
        self.assertIn('LOG_LINES = int("7")', text["opnsense/scripts/spngagent/agent.py"])

    def test_manifest_fields_and_scripts(self):
        values = build.read_settings(None)
        files = build.collect(values, BINARY)
        man = build.manifest(values, "1.2.3", files)
        self.assertEqual(man["name"], "os-spng-agent")
        self.assertEqual(man["version"], "1.2.3")
        self.assertEqual(man["abi"], values["PACKAGE_ABI"])
        self.assertEqual(man["licenses"], ["AGPLv3"])
        self.assertEqual(man["annotations"]["product_id"], "os-spng-agent")
        self.assertEqual(man["annotations"]["product_version"], "1.2.3")
        post = man["scripts"]["post-install"]
        for part in ("configd restart", "template reload OPNsense/SpngAgent", "template reload OPNsense/Syslog",
                     "register.php install os-spng-agent", values["PATH_MENU_CACHE"]):
            self.assertIn(part, post)
        self.assertIn("service spng_agent onestop", man["scripts"]["pre-deinstall"])
        self.assertIn("register.php remove os-spng-agent", man["scripts"]["post-deinstall"])


def test_key():
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    return key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                             serialization.NoEncryption())


class CommandLineTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.spng = self.tmp / "spng"
        self.spng.write_bytes(BINARY)

    def run_build(self, *args, env=None):
        environment = dict(os.environ)
        environment.pop("SPNG_REPO_KEY_B64", None)
        environment.update(env or {})
        return subprocess.run([sys.executable, str(ROOT / "build.py"), "--spng", str(self.spng), "--out",
                               str(self.tmp / "out"), *args], capture_output=True, text=True, env=environment)

    def test_cli_refuses_unsigned_without_flag(self):
        result = self.run_build("--version", "1.2.3")
        self.assertEqual(result.returncode, 1)
        self.assertIn("must be signed", result.stderr)

    def test_cli_refuses_a_bad_version(self):
        result = self.run_build("--version", "v1.2", "--unsigned")
        self.assertEqual(result.returncode, 1)
        self.assertIn("1.2.3", result.stderr)

    def test_cli_builds_an_unsigned_repo_for_tests(self):
        result = self.run_build("--version", "1.2.3", "--unsigned")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((self.tmp / "out" / "All" / "os-spng-agent-1.2.3.pkg").exists())
        self.assertIn("unsigned", result.stdout)

    def test_cli_builds_a_signed_repo(self):
        key = test_key()
        result = self.run_build("--version", "1.2.3", env={"SPNG_REPO_KEY_B64": base64.b64encode(key).decode()})
        self.assertEqual(result.returncode, 0, result.stderr)
        out = self.tmp / "out"
        for name in ("All/os-spng-agent-1.2.3.pkg", "spng.pub", "spng.conf", "setup.sh", "packagesite.pkg"):
            self.assertTrue((out / name).exists(), name)
        self.assertEqual((out / "spng.pub").read_bytes(), repo.public_key(key))
        with tarfile.open(out / "All" / "os-spng-agent-1.2.3.pkg", mode="r:xz") as tar:
            names = tar.getnames()
            manifest = json.loads(tar.extractfile("+MANIFEST").read())
        self.assertIn("/usr/local/bin/spng", names)
        self.assertEqual(manifest["files"]["/usr/local/bin/spng"]["perm"], "0755")
        self.assertIn("signed", result.stdout)

    def test_cli_takes_a_key_file_and_another_conf(self):
        key_file = self.tmp / "key.pem"
        key_file.write_bytes(test_key())
        other = conf(self.tmp, "REPO_NAME=other\nREPO_URL=https://pkg.example.org/x\n")
        result = self.run_build("--version", "2.0.0", "--key", str(key_file), "--conf", str(other))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('url: "https://pkg.example.org/x"', (self.tmp / "out" / "other.conf").read_text())


if __name__ == "__main__":
    unittest.main()


class PublishedKeyTest(unittest.TestCase):
    def test_published_pubkey_matches_the_format(self):
        pem = (ROOT / "spng.pub").read_bytes()
        key = serialization.load_pem_public_key(pem)
        self.assertEqual(key.key_size, 4096)

    def test_a_key_that_does_not_fit_the_published_one_is_refused(self):
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        spng = tmp / "spng"
        spng.write_bytes(BINARY)
        key_file = tmp / "key.pem"
        key_file.write_bytes(test_key())
        code = build.main(["--spng", str(spng), "--version", "1.0.0", "--out", str(tmp / "out"), "--key",
                           str(key_file), "--published-key", str(ROOT / "spng.pub")])
        self.assertEqual(code, 1)
        self.assertFalse((tmp / "out").exists())
