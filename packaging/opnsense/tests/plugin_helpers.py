"""Helpers for the tests of the plugin files: placeholders filled with test values, templates rendered like OPNsense."""

import importlib.util
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
SRC = ROOT / "plugin" / "src"
REPO = ROOT.parent.parent
sys.path.insert(0, str(ROOT))

try:
    import jinja2
except ImportError:  # the CI installs it; locally the template tests are skipped without it
    jinja2 = None


def defaults():
    """The default settings of build.py once it exists; a fixed list before."""
    try:
        import build
        values = {name: spec[0] for name, spec in build.SETTINGS.items()}
        values.update(build.derived_values())
        return values
    except ImportError:
        return dict(FALLBACK)


FALLBACK = {
    "PACKAGE_NAME": "os-spng-agent", "PATH_SPNG": "/usr/local/bin/spng", "PATH_CONFIG": "/usr/local/etc/spng/agent.conf",
    "PATH_STATUS": "/var/run/spng-agent/status.json", "PATH_CHECK_DIR": "/var/run/spng-agent/check",
    "PATH_BUFFER": "/var/db/spng-agent/buffer.jsonl",
    "PATH_LOG_DIR": "/var/log/spngagent", "SERVICE_NAME": "spng_agent", "SYSLOG_TAG": "spng-agent",
    "RESTART_DELAY_SECONDS": "5", "CHECK_TIMEOUT_SECONDS": "20", "LOG_LINES": "50", "STATUS_REFRESH_SECONDS": "10",
    "STATUS_STALE_SECONDS": "120", "SERVICE_TIMEOUT_SECONDS": "60", "REQUEST_TIMEOUT_SECONDS": "20",
    "LOG_DELAY_AFTER_APPLY_SECONDS": "3",
}

PLACEHOLDER = re.compile(r"@@([A-Z_]+)@@")


def fill(text, values):
    return PLACEHOLDER.sub(lambda m: values[m.group(1)], text)


def source(rel, values=None):
    return fill((SRC / rel).read_text(encoding="utf-8"), values or defaults())


def render(rel, general, values=None):
    """Renders a template the way the template engine of OPNsense does: the configuration as nested dicts and
    helpers.exists() for dotted paths. general None means the plugin was never saved."""
    text = source("opnsense/service/templates/OPNsense/SpngAgent/" + rel, values)
    config = {"OPNsense": {"SpngAgent": {"general": general}}} if general is not None else {"OPNsense": {}}

    class Helpers:
        def exists(self, path):
            node = config
            for part in path.split("."):
                if not isinstance(node, dict) or part not in node:
                    return False
                node = node[part]
            return True

    env = jinja2.Environment(keep_trailing_newline=True, trim_blocks=True)
    return env.from_string(text).render(helpers=Helpers(), **config)


def load_agent_script(tmp, values=None, **override):
    """Imports scripts/spngagent/agent.py with filled placeholders; override replaces settings."""
    vals = defaults()
    vals.update(override)
    path = Path(tmp) / "agent_script.py"
    path.write_text(source("opnsense/scripts/spngagent/agent.py", vals), encoding="utf-8", newline="\n")
    spec = importlib.util.spec_from_file_location("agent_script_%d" % id(path), path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module
