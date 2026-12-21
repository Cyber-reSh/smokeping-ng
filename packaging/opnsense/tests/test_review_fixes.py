"""Cases from the final review: what OPNsense core expects from the plugin, updates and removal."""

import configparser
import io
import json
import shutil
import tempfile
import time
import unittest
import xml.etree.ElementTree as ET
from contextlib import redirect_stdout
from pathlib import Path

from plugin_helpers import REPO, defaults, load_agent_script, source

import build  # noqa: E402

BINARY = b"\x7fELF fake spng"
VIEW = "opnsense/mvc/app/views/OPNsense/SpngAgent/index.volt"
FORM = "opnsense/mvc/app/controllers/OPNsense/SpngAgent/forms/general.xml"


def temp_dir(test):
    tmp = Path(tempfile.mkdtemp())
    test.addCleanup(shutil.rmtree, tmp)
    return tmp


class ServiceActionsTest(unittest.TestCase):
    def test_service_actions_answer_ok_as_core_expects(self):
        # ApiMutableServiceControllerBase::reconfigureAction treats every answer other than "OK" as a failure;
        # configd answers "OK" for type:script after exit code 0.
        actions = configparser.ConfigParser(interpolation=None)
        actions.read_string(source("opnsense/service/conf/actions.d/actions_spngagent.conf"))
        for name in ("start", "stop", "restart"):
            with self.subTest(action=name):
                self.assertEqual(actions[name]["type"].strip(), "script")

    def test_stop_of_a_stopped_agent_succeeds(self):
        mod = load_agent_script(temp_dir(self))
        calls = []
        mod.service_running = lambda: False
        mod.service = lambda action: calls.append(action) or (1, "spng_agent not running?")
        with redirect_stdout(io.StringIO()):
            code = mod.main(["stop"])
        self.assertEqual(code, 0)
        self.assertEqual(calls, [])

    @unittest.skipUnless(shutil.which("sh"), "needs sh")
    def test_start_returns_although_the_service_leaves_a_child_running(self):
        # daemon(8) keeps running with the output of its caller; reading a pipe would wait for its end.
        tmp = temp_dir(self)
        script = tmp / "service.sh"
        script.write_text("#!/bin/sh\n(sleep 10) &\necho \"Starting spng_agent.\"\n", newline="\n")
        mod = load_agent_script(tmp, SERVICE_TIMEOUT_SECONDS="3", PATH_CONFIG=(tmp / "etc" / "agent.conf").as_posix(),
                                PATH_CHECK_DIR=(tmp / "check").as_posix())
        mod.SERVICE_COMMAND = [shutil.which("sh"), script.as_posix()]
        started = time.monotonic()
        code, output = mod.service("start")
        self.assertLess(time.monotonic() - started, 2.5)
        self.assertEqual(code, 0)
        self.assertIn("Starting spng_agent.", output)

    def test_service_calls_wait_as_long_as_the_setting_says(self):
        mod = load_agent_script(temp_dir(self), SERVICE_TIMEOUT_SECONDS="7")
        self.assertEqual(mod.SERVICE_TIMEOUT_SECONDS, 7)
        self.assertNotIn("timeout=60", source("opnsense/scripts/spngagent/agent.py"))


class StatusContentTest(unittest.TestCase):
    def test_status_with_null_time_gives_the_readable_message(self):
        tmp = temp_dir(self)
        status = tmp / "status.json"
        status.write_text(json.dumps({"connected": True, "updatedAt": None}))
        mod = load_agent_script(tmp, PATH_STATUS=status.as_posix())
        mod.service_running = lambda: True
        result = mod.info()
        self.assertIsNone(result["status"])
        self.assertIn("cannot be read", result["message"])


class AllowedNetworksFormTest(unittest.TestCase):
    def test_allowed_networks_use_a_token_list(self):
        # A NetworkField with AsList returns {net: {value, selected}}; a plain text input shows that as empty.
        fields = {f.findtext("id"): f for f in ET.fromstring(source(FORM)).iter("field")}
        allow = fields["spngagent.general.allow"]
        self.assertEqual(allow.findtext("type"), "select_multiple")
        self.assertEqual(allow.findtext("style"), "tokenize")
        self.assertEqual(allow.findtext("allownew"), "true")

    def test_connection_test_sends_the_networks_as_one_string(self):
        self.assertIn("allow: ($('#spngagent\\\\.general\\\\.allow').val() || []).join(',')", source(VIEW))


class PageTimingTest(unittest.TestCase):
    def test_page_waits_follow_the_settings(self):
        raw = (build.SOURCE / VIEW).read_text(encoding="utf-8")
        for name in ("REQUEST_TIMEOUT_SECONDS", "CHECK_TIMEOUT_SECONDS", "LOG_DELAY_AFTER_APPLY_SECONDS",
                     "STATUS_REFRESH_SECONDS"):
            self.assertIn("@@%s@@" % name, raw)
        for literal in ("20000", "3000", "+ 15"):
            self.assertNotIn(literal, raw)


class LogPathTest(unittest.TestCase):
    def test_log_path_comes_from_the_syslog_template(self):
        self.assertNotIn("PATH_LOG_DIR", build.SETTINGS)
        names = [p.stem for p in (build.SOURCE / "opnsense/service/templates/OPNsense/Syslog/local").glob("*.conf")]
        self.assertEqual(len(names), 1)
        self.assertEqual(build.derived_values()["PATH_LOG_DIR"], "/var/log/%s" % names[0])
        menu = source("opnsense/mvc/app/models/OPNsense/SpngAgent/Menu/Menu.xml")
        self.assertIn("/ui/diagnostics/log/core/%s" % names[0], menu)


class PackageScriptsTest(unittest.TestCase):
    def scripts(self, conf_text=""):
        conf = temp_dir(self) / "plugin.conf"
        conf.write_text(conf_text)
        values = build.read_settings(conf)
        files = build.collect(values, BINARY)
        return values, build.manifest(values, "1.0.0", files)["scripts"]

    def test_update_keeps_the_agent_running(self):
        values, scripts = self.scripts()
        self.assertIn('if [ "${PKG_UPGRADE}" != "true" ]', scripts["pre-deinstall"])
        post = scripts["post-install"]
        self.assertIn('_enable="YES"', post)
        self.assertIn("/usr/sbin/service %s restart" % values["SERVICE_NAME"], post)
        self.assertLess(post.index("template reload OPNsense/SpngAgent"), post.index("restart > /dev/null"))

    def test_removal_deletes_the_configuration_with_the_token(self):
        values, scripts = self.scripts("PATH_CONFIG=/opt/x/agent.conf\nSERVICE_NAME=probe_agent\n")
        post = scripts["post-deinstall"]
        self.assertIn('if [ "${PKG_UPGRADE}" != "true" ]', post)
        self.assertIn("rm -f", post)
        for path in ("/opt/x/agent.conf", "/etc/rc.conf.d/probe_agent", values["PATH_STATUS"], values["PATH_BUFFER"]):
            self.assertIn(path, post)

    def test_acl_cache_is_cleared(self):
        _, scripts = self.scripts("PATH_ACL_CACHE=/tmp/acl.json\n")
        for name in ("post-install", "post-deinstall"):
            with self.subTest(script=name):
                self.assertRegex(scripts[name], r"(?m)^rm -f .*/tmp/acl\.json")


class BootTest(unittest.TestCase):
    def test_rc_script_prepares_private_folders_at_every_start(self):
        script = source("etc/rc.d/@@SERVICE_NAME@@")
        self.assertIn('start_precmd="%s_prestart"' % defaults()["SERVICE_NAME"], script)
        self.assertIn("mkdir -p -m 0700", script)
        self.assertIn(defaults()["PATH_CHECK_DIR"], script)
        self.assertIn("chmod 0600", script)

    def test_boot_start_is_left_to_opnsense(self):
        # rc.freebsd starts every service enabled in /etc/rc.conf.d; a bootup hook would start it a second time.
        self.assertNotIn("bootup", source("etc/inc/plugins.inc.d/spngagent.inc"))


class PublishWorkflowTest(unittest.TestCase):
    def test_package_source_is_built_for_tags_only(self):
        text = (REPO / ".github/workflows/build.yml").read_text(encoding="utf-8")
        job = text[text.index("  opnsense:"):text.index("  pages:")]
        self.assertIn("if: startsWith(github.ref, 'refs/tags/v')", job)


if __name__ == "__main__":
    unittest.main()
