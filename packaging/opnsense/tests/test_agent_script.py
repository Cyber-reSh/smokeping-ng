"""The configd script scripts/spngagent/agent.py: status, log and the connection test."""

import io
import json
import os
import sys
import tempfile
import time
import unittest
from contextlib import redirect_stdout
from datetime import datetime, timedelta, timezone
from pathlib import Path

from plugin_helpers import load_agent_script


class ScriptTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.check_dir = self.tmp / "check"
        self.check_dir.mkdir()
        self.mod = load_agent_script(self.tmp, PATH_STATUS=(self.tmp / "status.json").as_posix(),
                                     PATH_LOG_DIR=(self.tmp / "log").as_posix(),
                                     PATH_CHECK_DIR=self.check_dir.as_posix(),
                                     PATH_CONFIG=(self.tmp / "etc" / "agent.conf").as_posix(), LOG_LINES="3",
                                     STATUS_STALE_SECONDS="60", CHECK_TIMEOUT_SECONDS="2")
        self.running = True
        self.mod.service_running = lambda: self.running

    def tearDown(self):
        import shutil
        shutil.rmtree(self.tmp, ignore_errors=True)

    def call(self, *argv):
        out = io.StringIO()
        with redirect_stdout(out):
            code = self.mod.main(list(argv))
        return code, json.loads(out.getvalue())

    def write_status(self, age_seconds, **fields):
        updated = datetime.now(timezone.utc) - timedelta(seconds=age_seconds)
        data = {"version": "0.21.0", "connected": True, "checks": 4, "buffered": 0,
                "updatedAt": updated.isoformat().replace("+00:00", "Z")}
        data.update(fields)
        (self.tmp / "status.json").write_text(json.dumps(data))

    def test_info_running_and_fresh(self):
        self.write_status(5)
        _, info = self.call("info")
        self.assertTrue(info["running"])
        self.assertFalse(info["stale"])
        self.assertEqual(info["status"]["checks"], 4)
        self.assertIn("reports", info["message"])

    def test_info_stale(self):
        self.write_status(300)
        _, info = self.call("info")
        self.assertTrue(info["stale"])
        self.assertIn("has not reported", info["message"])

    def test_info_missing_status_file(self):
        _, info = self.call("info")
        self.assertIsNone(info["status"])
        self.assertIn("no status yet", info["message"])

    def test_info_broken_json(self):
        (self.tmp / "status.json").write_text("{broken")
        _, info = self.call("info")
        self.assertIsNone(info["status"])
        self.assertIn("cannot be read", info["message"])

    def test_info_not_running(self):
        self.running = False
        self.write_status(5)
        _, info = self.call("info")
        self.assertFalse(info["running"])
        self.assertIn("not running", info["message"])

    def test_every_info_case_has_its_own_message(self):
        messages = set()
        for case in ("fresh", "stale", "missing", "broken", "stopped"):
            (self.tmp / "status.json").unlink(missing_ok=True)
            self.running = case != "stopped"
            if case in ("fresh", "stopped"):
                self.write_status(5)
            elif case == "stale":
                self.write_status(300)
            elif case == "broken":
                (self.tmp / "status.json").write_text("{")
            messages.add(self.call("info")[1]["message"])
        self.assertEqual(len(messages), 5)

    def write_log(self, name, *messages):
        folder = self.tmp / "log"
        folder.mkdir(exist_ok=True)
        lines = ['<29>1 2026-12-16T19:10:47+01:00 firewall.example spng-agent 53751 - [meta sequenceId="%d"] %s'
                 % (n, m) for n, m in enumerate(messages, 1)]
        (folder / name).write_text("\n".join(lines) + "\n")

    def test_log_strips_control_characters_and_takes_the_last_lines(self):
        self.write_log("spngagent_20261216.log", "one", "two", "three\x1b[31m red", "four\x07", "five")
        _, log = self.call("log")
        self.assertEqual(log["lines"], ["three[31m red", "four", "five"])

    def test_log_reads_the_dated_files_of_opnsense(self):
        # OPNsense 26.7 writes <name>_YYYYMMDD.log, one file a day; a latest.log may be missing.
        self.write_log("spngagent_20261214.log", "older")
        self.write_log("spngagent_20261215.log", "yesterday 1", "yesterday 2", "yesterday 3")
        self.write_log("spngagent_20261216.log", "today 1")
        _, log = self.call("log")
        self.assertEqual(log["lines"], ["yesterday 2", "yesterday 3", "today 1"])

    def test_log_reads_latest_log_once(self):
        self.write_log("spngagent_20261216.log", "a", "b")
        (self.tmp / "log" / "latest.log").write_text((self.tmp / "log" / "spngagent_20261216.log").read_text())
        _, log = self.call("log")
        self.assertEqual(log["lines"], ["a", "b"])

    def test_log_keeps_lines_without_syslog_header(self):
        (self.tmp / "log").mkdir()
        (self.tmp / "log" / "spngagent_20261216.log").write_text("plain line\n")
        _, log = self.call("log")
        self.assertEqual(log["lines"], ["plain line"])

    def test_log_without_file_says_so(self):
        _, log = self.call("log")
        self.assertEqual(log["lines"], [])
        self.assertIn("no log", log["message"])

    def fake_spng(self, body):
        path = self.tmp / "fake_spng.py"
        path.write_text("import sys, time\n" + body, encoding="utf-8")
        self.mod.spng_command = lambda conf: [sys.executable, str(path), conf]

    def conf_file(self):
        path = self.check_dir / "check-1.conf"
        path.write_text("server = https://x\ntoken = spng_x\n")
        return path

    def test_check_refuses_a_path_outside_the_check_folder(self):
        outside = self.tmp / "agent.conf"
        outside.write_text("x")
        code, rep = self.call("check", str(outside))
        self.assertEqual(code, 1)
        self.assertFalse(rep["ok"])
        self.assertIn("check folder", rep["checks"][0]["message"])
        self.assertTrue(outside.exists())

    def test_check_passes_the_answer_of_spng_and_deletes_the_file(self):
        self.fake_spng('print(\'{"ok": true, "checks": [{"name": "config", "ok": true, "skipped": false, "message": "fine"}]}\')\n')
        path = self.conf_file()
        _, rep = self.call("check", str(path))
        self.assertTrue(rep["ok"])
        self.assertFalse(path.exists())

    def test_check_deletes_the_file_on_failure(self):
        self.fake_spng('print(\'{"ok": false, "checks": []}\'); sys.exit(1)\n')
        path = self.conf_file()
        _, rep = self.call("check", str(path))
        self.assertFalse(rep["ok"])
        self.assertFalse(path.exists())

    def test_check_deletes_the_file_on_timeout(self):
        self.fake_spng("time.sleep(10)\n")
        path = self.conf_file()
        start = time.monotonic()
        _, rep = self.call("check", str(path))
        self.assertLess(time.monotonic() - start, 8)
        self.assertFalse(rep["ok"])
        self.assertIn("did not answer within 2 s", rep["checks"][0]["message"])
        self.assertFalse(path.exists())

    def test_check_with_broken_output_says_so(self):
        self.fake_spng("print('not json')\n")
        _, rep = self.call("check", str(self.conf_file()))
        self.assertFalse(rep["ok"])
        self.assertIn("could not be read", rep["checks"][0]["message"])

    def test_check_without_program_file_says_what_to_do(self):
        self.mod.spng_command = lambda conf: [str(self.tmp / "missing-spng"), conf]
        path = self.conf_file()
        _, rep = self.call("check", str(path))
        self.assertFalse(rep["ok"])
        self.assertIn("Reinstall the plugin", rep["checks"][0]["hint"])
        self.assertFalse(path.exists())

    def test_secure_makes_the_configuration_private(self):
        conf = self.tmp / "etc" / "agent.conf"
        conf.parent.mkdir()
        conf.write_text("token = spng_x\n")
        os.chmod(conf, 0o644)
        self.mod.secure()
        if os.name == "posix":
            self.assertEqual(conf.stat().st_mode & 0o777, 0o600)
            self.assertEqual(conf.parent.stat().st_mode & 0o777, 0o700)
            self.assertEqual(self.check_dir.stat().st_mode & 0o777, 0o700)


if __name__ == "__main__":
    unittest.main()
