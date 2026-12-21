#!/usr/local/bin/python3
"""Smokeping-ng satellite on OPNsense: the actions configd runs as root.

    agent.py start|stop|restart|status   control the service @@SERVICE_NAME@@
    agent.py info                        state of the service and of the satellite, as JSON
    agent.py log                         latest lines of the log, as JSON
    agent.py check PATH                  connection test with a temporary configuration, as JSON; PATH is deleted

Every answer for the page is JSON with a readable message, also when something fails.
SPDX-License-Identifier: AGPL-3.0-only
"""

import json
import os
import re
import subprocess
import sys
import tempfile
from datetime import datetime, timezone
from pathlib import Path

SERVICE_NAME = "@@SERVICE_NAME@@"
PATH_SPNG = "@@PATH_SPNG@@"
PATH_CONFIG = "@@PATH_CONFIG@@"
PATH_STATUS = "@@PATH_STATUS@@"
PATH_CHECK_DIR = "@@PATH_CHECK_DIR@@"
PATH_LOG_DIR = "@@PATH_LOG_DIR@@"
SERVICE_COMMAND = ["/usr/sbin/service"]
LOG_LINES = int("@@LOG_LINES@@")
STATUS_STALE_SECONDS = int("@@STATUS_STALE_SECONDS@@")
CHECK_TIMEOUT_SECONDS = int("@@CHECK_TIMEOUT_SECONDS@@")
SERVICE_TIMEOUT_SECONDS = int("@@SERVICE_TIMEOUT_SECONDS@@")

CONTROL = re.compile(r"[\x00-\x08\x0b-\x1f\x7f]")
# Header of a syslog line (RFC 5424) as OPNsense writes it: <prio>1 time host tag pid - [meta ...] message
SYSLOG_HEADER = re.compile(r"^<\d+>1 \S+ \S+ \S+ \S+ \S+ (?:\[[^\]]*\] )?")


def emit(data):
    print(json.dumps(data))


def service(action):
    """Runs the rc script and returns (exit code, output). The output goes to a file: daemon(8) keeps running with
    the output of its caller, and reading a pipe would wait until the satellite stops."""
    try:
        with tempfile.TemporaryFile(mode="w+") as out:
            result = subprocess.run(SERVICE_COMMAND + [SERVICE_NAME, action], stdin=subprocess.DEVNULL, stdout=out,
                                    stderr=subprocess.STDOUT, text=True, timeout=SERVICE_TIMEOUT_SECONDS)
            out.seek(0)
            return result.returncode, out.read().strip()
    except (OSError, subprocess.TimeoutExpired) as problem:
        return 1, "The service %s could not be called: %s" % (SERVICE_NAME, problem)


def service_running():
    code, _ = service("status")
    return code == 0


def secure():
    """Keeps the configuration with the token readable for root only."""
    conf = Path(PATH_CONFIG)
    for folder in (conf.parent, Path(PATH_CHECK_DIR)):
        folder.mkdir(parents=True, exist_ok=True)
        os.chmod(folder, 0o700)
    if conf.exists():
        os.chmod(conf, 0o600)


def parse_time(text):
    text = text.strip()
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    # Go writes up to nine digits of fractions; Python reads six.
    text = re.sub(r"(\.\d{6})\d+", r"\1", text)
    return datetime.fromisoformat(text)


def info():
    running = service_running()
    status, stale, message = None, False, ""
    try:
        status = json.loads(Path(PATH_STATUS).read_text(encoding="utf-8"))
        age = (datetime.now(timezone.utc) - parse_time(status["updatedAt"])).total_seconds()
        stale = age > STATUS_STALE_SECONDS
    except FileNotFoundError:
        status = None
    except (ValueError, KeyError, TypeError, AttributeError, OSError):
        status = None
        message = ("The status file %s cannot be read. Restart the satellite; if this stays, look at its log."
                   % PATH_STATUS)
    if not running:
        message = ("The satellite is not running. Switch it on, press Apply, and look at the log below if it stops "
                   "again.")
    elif message:
        pass
    elif status is None:
        message = "The satellite runs and has written no status yet. Wait a moment; the page refreshes itself."
    elif stale:
        message = ("The satellite runs but has not reported for more than %d s. Look at the log below; restart the "
                   "satellite if it hangs." % STATUS_STALE_SECONDS)
    elif status.get("connected"):
        message = "The satellite runs and reports to the server."
    else:
        message = "The satellite runs and reports, but cannot reach or use the server: %s" % (
            status.get("problem") or "no reason given.")
    return {"running": running, "status": status, "stale": stale, "message": message}


def log_files():
    """The log files of the satellite, oldest first. OPNsense writes one file a day (<name>_YYYYMMDD.log); a
    latest.log pointing to the newest one is read only once."""
    folder = Path(PATH_LOG_DIR)
    files, seen = [], set()
    for path in sorted(folder.glob("*.log"), key=lambda p: (p.name == "latest.log", p.name)):
        real = path.resolve()
        if real in seen or path.name == "latest.log" and files and path.read_bytes() == files[-1].read_bytes():
            continue
        seen.add(real)
        files.append(path)
    return files


def log():
    try:
        files = log_files()
        lines = []
        for path in reversed(files):
            with path.open("r", encoding="utf-8", errors="replace") as handle:
                lines = handle.read().splitlines() + lines
            if len(lines) >= LOG_LINES:
                break
    except OSError as problem:
        return {"lines": [], "message": "The log in %s cannot be read: %s." % (PATH_LOG_DIR, problem)}
    if not files:
        return {"lines": [], "message": "There is no log yet. The satellite writes one once it runs."}
    return {"lines": [CONTROL.sub("", SYSLOG_HEADER.sub("", line)) for line in lines[-LOG_LINES:]], "message": ""}


def spng_command(conf):
    return [PATH_SPNG, "satellite", "check", "--json", "--config", conf]


def failed(message, hint):
    return {"ok": False, "checks": [{"name": "config", "ok": False, "skipped": False, "message": message,
                                     "hint": hint}]}


def check(path):
    target = Path(path)
    folder = Path(PATH_CHECK_DIR).resolve()
    try:
        inside = target.resolve().parent == folder
    except OSError:
        inside = False
    if not inside:
        return failed("The connection test takes only files from the check folder %s." % PATH_CHECK_DIR,
                      "Start the test with the button Test connection on the page.")
    try:
        try:
            result = subprocess.run(spng_command(str(target)), capture_output=True, text=True,
                                    timeout=CHECK_TIMEOUT_SECONDS)
        except FileNotFoundError:
            return failed("The program file %s is missing." % PATH_SPNG,
                          "Reinstall the plugin under System > Firmware > Plugins.")
        except subprocess.TimeoutExpired:
            return failed("The connection test did not answer within %d s." % CHECK_TIMEOUT_SECONDS,
                          "Check that the firewall reaches the server, then test again.")
        try:
            data = json.loads(result.stdout)
            if not isinstance(data, dict) or "checks" not in data:
                raise ValueError("no checks")
        except ValueError:
            return failed("The answer of the connection test could not be read.",
                          "Update the plugin; if this stays, look at System > Log Files > Backend.")
        return data
    finally:
        try:
            target.unlink()
        except FileNotFoundError:
            pass


def main(argv):
    if not argv:
        print(__doc__)
        return 2
    action = argv[0]
    if action in ("start", "restart"):
        secure()
        code, output = service(action)
        print(output)
        return code
    if action == "stop" and not service_running():
        # Apply stops a switched-off satellite; a stopped satellite counts as stopped.
        print("The satellite %s is not running." % SERVICE_NAME)
        return 0
    if action in ("stop", "status"):
        code, output = service(action)
        print(output)
        return code
    if action == "info":
        emit(info())
        return 0
    if action == "log":
        emit(log())
        return 0
    if action == "check":
        if len(argv) != 2:
            emit(failed("The connection test needs the path of a configuration.",
                        "Start the test with the button Test connection on the page."))
            return 1
        data = check(argv[1])
        emit(data)
        return 0 if data.get("ok") else 1
    print("Unknown action %r. Use start, stop, restart, status, info, log or check." % action)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
