"""Structure, model and templates of the plugin os-spng-agent."""

import configparser
import shutil
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

from plugin_helpers import REPO, SRC, defaults, jinja2, render, source

MODEL = "opnsense/mvc/app/models/OPNsense/SpngAgent/"


class StructureTest(unittest.TestCase):
    def test_all_xml_files_parse(self):
        files = sorted(SRC.rglob("*.xml"))
        self.assertGreaterEqual(len(files), 4)
        for path in files:
            with self.subTest(path=path.name):
                ET.fromstring(source(str(path.relative_to(SRC))))

    def test_model_has_the_fields_and_messages(self):
        model = ET.fromstring(source(MODEL + "SpngAgent.xml"))
        self.assertEqual(model.findtext("mount"), "//OPNsense/SpngAgent")
        general = model.find("items/general")
        types = {child.tag: child.get("type") for child in general}
        self.assertEqual(types, {"enabled": "BooleanField", "server": "UrlField", "token": "TextField",
                                 "allow": "NetworkField"})
        self.assertEqual(general.findtext("enabled/Default"), "0")
        self.assertEqual(general.findtext("allow/AsList"), "Y")
        self.assertIn("spng_", general.findtext("token/Mask"))
        text = ET.tostring(model, encoding="unicode") + source(MODEL + "SpngAgent.php")
        for message in ("Enter the address of your Smokeping-ng server",
                        "The token starts with spng_. Copy it from the page Satellites of your server.",
                        "Write networks like 10.0.0.0/8, separated by commas.",
                        "Paste the token of the satellite; the server shows it once when you add the satellite."):
            self.assertIn(message, text)

    def test_acl_and_menu_point_to_the_page(self):
        acl = source(MODEL + "ACL/ACL.xml")
        self.assertIn("<pattern>ui/spngagent/*</pattern>", acl)
        self.assertIn("<pattern>api/spngagent/*</pattern>", acl)
        menu = ET.fromstring(source(MODEL + "Menu/Menu.xml"))
        entry = menu.find("Services/SpngAgent")
        self.assertEqual(entry.get("VisibleName"), "Smokeping-ng Satellite")
        self.assertEqual(entry.find("Settings").get("url"), "/ui/spngagent/")

    def test_configd_actions_never_take_the_token(self):
        actions = configparser.ConfigParser(interpolation=None)
        actions.read_string(source("opnsense/service/conf/actions.d/actions_spngagent.conf"))
        self.assertEqual(set(actions.sections()), {"start", "stop", "restart", "status", "info", "log", "check"})
        for name in actions.sections():
            with self.subTest(action=name):
                params = actions[name].get("parameters", "").strip()
                self.assertEqual(params, "%s" if name == "check" else "")
                self.assertIn("/usr/local/opnsense/scripts/spngagent/agent.py " + name, actions[name]["command"])

    def test_targets_name_the_settings(self):
        targets = source("opnsense/service/templates/OPNsense/SpngAgent/+TARGETS")
        self.assertIn("agent.conf:" + defaults()["PATH_CONFIG"], targets)
        self.assertIn("rc.conf.d:/etc/rc.conf.d/" + defaults()["SERVICE_NAME"], targets)

    def test_rc_script_is_posix_sh(self):
        script = source("etc/rc.d/@@SERVICE_NAME@@")
        for part in ("/usr/sbin/daemon", '"-r -R ', " -S -T " + defaults()["SYSLOG_TAG"], "satellite run --config",
                     "run_rc_command"):
            self.assertIn(part, script)
        if shutil.which("sh"):
            with tempfile.TemporaryDirectory() as tmp:
                path = Path(tmp) / "rc"
                path.write_text(script, newline="\n")
                result = subprocess.run(["sh", "-n", str(path)], capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)

    def test_syslog_filter_uses_the_tag(self):
        text = source("opnsense/service/templates/OPNsense/Syslog/local/spngagent.conf")
        self.assertIn('program("%s")' % defaults()["SYSLOG_TAG"], text)


@unittest.skipIf(jinja2 is None, "jinja2 is missing")
class TemplateTest(unittest.TestCase):
    GENERAL = {"enabled": "1", "server": "https://spng.example.org", "token": "spng_abcdefghijklmnopqrstuvwx",
               "allow": "10.0.0.0/8,192.0.2.0/24"}

    def lines(self, text):
        return [line for line in text.splitlines() if line and not line.startswith("#")]

    def test_agent_conf_with_one_and_more_networks(self):
        lines = self.lines(render("agent.conf", self.GENERAL))
        self.assertEqual(lines, ["server = https://spng.example.org", "token = spng_abcdefghijklmnopqrstuvwx",
                                 "allow = 10.0.0.0/8, 192.0.2.0/24", "status = " + defaults()["PATH_STATUS"],
                                 "buffer = " + defaults()["PATH_BUFFER"]])
        one = dict(self.GENERAL, allow="10.0.0.0/8")
        self.assertIn("allow = 10.0.0.0/8", self.lines(render("agent.conf", one)))

    def test_agent_conf_without_networks_has_no_allow_line(self):
        lines = self.lines(render("agent.conf", dict(self.GENERAL, allow="")))
        self.assertFalse([line for line in lines if line.startswith("allow")])

    def test_agent_conf_follows_other_settings(self):
        values = dict(defaults(), PATH_STATUS="/tmp/elsewhere.json")
        self.assertIn("status = /tmp/elsewhere.json", render("agent.conf", self.GENERAL, values))

    def test_rc_conf_follows_enabled(self):
        name = defaults()["SERVICE_NAME"]
        self.assertIn('%s_enable="YES"' % name, render("rc.conf.d", self.GENERAL))
        self.assertIn('%s_enable="NO"' % name, render("rc.conf.d", dict(self.GENERAL, enabled="0")))
        self.assertIn('%s_enable="NO"' % name, render("rc.conf.d", None))
        self.assertIn('%s_config="%s"' % (name, defaults()["PATH_CONFIG"]), render("rc.conf.d", self.GENERAL))

    @unittest.skipIf(shutil.which("go") is None, "go is missing")
    def test_agent_conf_is_parsed_by_spng(self):
        conf = render("agent.conf", dict(self.GENERAL, server="http://127.0.0.1:1"))
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "agent.conf"
            path.write_text(conf, newline="\n")
            result = subprocess.run(["go", "run", "./cmd/spng", "satellite", "check", "--json", "--config", str(path)],
                                    cwd=REPO, capture_output=True, text=True, timeout=300)
        self.assertIn('"name": "config"', result.stdout, result.stderr)
        import json
        checks = {c["name"]: c for c in json.loads(result.stdout)["checks"]}
        self.assertTrue(checks["config"]["ok"], checks["config"])
        self.assertFalse(checks["server"]["ok"])


if __name__ == "__main__":
    unittest.main()
