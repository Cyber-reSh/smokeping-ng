#!/usr/bin/env python3
"""Builds the OPNsense plugin os-spng-agent and its signed package source.

    python packaging/opnsense/build.py --spng PATH --version X.Y.Z --out DIR [--conf FILE] [--key FILE] [--mtime N]

PATH is the FreeBSD program file spng of the release. The private key of the source comes from --key (PEM) or from
the environment variable SPNG_REPO_KEY_B64 (PEM in Base64, as the CI keeps it). --unsigned builds a source without
signature, for tests only.

Every value that shapes the plugin is a setting: SETTINGS below holds its default, its rule and what it does. A file
in the format of plugin.conf (NAME=value) changes them. The plugin files carry @@NAME@@ where a setting goes.
"""

import argparse
import base64
import binascii
import os
import re
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import repo  # noqa: E402

PLUGIN = HERE / "plugin"
SOURCE = PLUGIN / "src"
DEFAULT_CONF = HERE / "plugin.conf"

ABSOLUTE = ("pattern", r"/[A-Za-z0-9._/-]+", "an absolute path such as /usr/local/etc/spng/agent.conf")
HTTPS = ("pattern", r"https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~/-]*[A-Za-z0-9._~-])?",
         "an https address without a slash at the end")
NAME = ("pattern", r"[a-z][a-z0-9_]*", "lower-case letters, digits and _ , starting with a letter")

SETTINGS = {
    "PACKAGE_NAME": ("os-spng-agent", ("pattern", r"os-[a-z0-9-]+", "os- followed by lower-case letters, digits and -"),
                     "Name of the package in System > Firmware > Plugins."),
    "PACKAGE_MAINTAINER": ("https://github.com/brightcolor/spng/issues", ("pattern", r"\S+", "not empty"),
                           "Contact shown with the plugin."),
    "PACKAGE_WWW": ("https://github.com/brightcolor/spng", HTTPS, "Web site shown with the plugin."),
    "PACKAGE_TIER": ("3", ("choice", ("1", "2", "3", "4")), "Tier in the plugin list of OPNsense; 3 is community."),
    "PACKAGE_ABI": ("FreeBSD:*:amd64", ("pattern", r"FreeBSD:[0-9*]+:[a-z0-9_*]+", "FreeBSD:<version>:<arch>"),
                    "Systems the package installs on; it carries a program file for amd64."),
    "PACKAGE_ARCH": ("freebsd:*:x86:64", ("pattern", r"\S+", "not empty"), "Architecture string of the package."),
    "PATH_SPNG": ("/usr/local/bin/spng", ABSOLUTE, "Where the program file spng is installed."),
    "PATH_CONFIG": ("/usr/local/etc/spng/agent.conf", ABSOLUTE, "Configuration of the agent; it holds the token."),
    "PATH_STATUS": ("/var/run/spng-agent/status.json", ABSOLUTE, "Status file the agent writes for the page."),
    "PATH_BUFFER": ("/var/db/spng-agent/buffer.jsonl", ABSOLUTE,
                    "File for rounds that wait for the server, so that they survive a restart of the agent."),
    "PATH_CHECK_DIR": ("/var/run/spng-agent/check", ABSOLUTE, "Folder for the short-lived files of Test connection."),
    "PATH_MENU_CACHE": ("/var/lib/php/tmp/opnsense_menu_cache.xml", ABSOLUTE,
                        "Menu cache of OPNsense, removed so that the new menu entry appears."),
    "PATH_ACL_CACHE": ("/var/lib/php/tmp/opnsense_acl_cache.json", ABSOLUTE,
                       "Privilege cache of OPNsense, removed so that the new privilege appears for every user."),
    "SERVICE_NAME": ("spng_agent", NAME, "Name of the rc service."),
    "SYSLOG_TAG": ("spng-agent", ("pattern", r"[a-z][a-z0-9-]*", "lower-case letters, digits and -"),
                   "Tag of the log lines of the agent."),
    "RESTART_DELAY_SECONDS": ("5", ("range", 1, 300), "Wait before daemon(8) restarts a crashed agent, in seconds."),
    "CHECK_TIMEOUT_SECONDS": ("20", ("range", 5, 120), "Longest wait for Test connection, in seconds."),
    "SERVICE_TIMEOUT_SECONDS": ("60", ("range", 5, 600),
                                "Longest wait for the rc script to start, stop or restart the agent, in seconds."),
    "REQUEST_TIMEOUT_SECONDS": ("20", ("range", 5, 300),
                                "Longest wait of the page for an answer of the firewall, in seconds. Test connection "
                                "waits this long on top of its own limit."),
    "LOG_DELAY_AFTER_APPLY_SECONDS": ("3", ("range", 0, 60),
                                      "Wait after Apply before the page reloads the log, in seconds, so that the "
                                      "first lines of the restarted agent appear."),
    "LOG_LINES": ("50", ("range", 1, 1000), "Lines of the log the page shows."),
    "STATUS_REFRESH_SECONDS": ("10", ("range", 2, 300), "How often the page refreshes the state, in seconds."),
    "STATUS_STALE_SECONDS": ("120", ("range", 30, 3600),
                             "A status older than this counts as not reporting, in seconds."),
    "REPO_NAME": ("spng", NAME, "Name of the package source on the firewall."),
    "REPO_URL": ("https://spng.dev/opnsense", HTTPS, "Address of the package source."),
    "REPO_PRIORITY": ("5", ("range", 0, 100), "Priority of the package source in pkg."),
}

EXECUTABLE = {"bin/spng", "etc/rc.d/@@SERVICE_NAME@@", "opnsense/scripts/spngagent/agent.py"}
PLACEHOLDER = re.compile(r"@@([A-Z_]+)@@")
SEMVER = re.compile(r"[0-9]+\.[0-9]+\.[0-9]+")


class SettingsError(Exception):
    pass


def check_value(name, value):
    if name not in SETTINGS:
        raise SettingsError("The setting %s is unknown. Use one of: %s." % (name, ", ".join(sorted(SETTINGS))))
    _, rule, help_text = SETTINGS[name]
    kind = rule[0]
    ok = True
    if kind == "pattern":
        ok = re.fullmatch(rule[1], value) is not None
        wanted = rule[2]
    elif kind == "range":
        ok = value.isdigit() and rule[1] <= int(value) <= rule[2]
        wanted = "a whole number from %d to %d" % (rule[1], rule[2])
    else:
        ok = value in rule[1]
        wanted = "one of " + ", ".join(rule[1])
    if not ok:
        raise SettingsError("The setting %s=%r is not usable: use %s. (%s)" % (name, value, wanted, help_text))


def read_settings(path):
    values = {name: spec[0] for name, spec in SETTINGS.items()}
    if path is not None and Path(path).exists():
        for number, line in enumerate(Path(path).read_text(encoding="utf-8").splitlines(), 1):
            line = line.split("#", 1)[0].strip()
            if not line:
                continue
            if "=" not in line:
                raise SettingsError("Line %d of %s has no \"=\". Write one setting per line as NAME=value."
                                    % (number, path))
            name, value = (part.strip() for part in line.split("=", 1))
            check_value(name, value)
            values[name] = value
    for name, value in values.items():
        check_value(name, value)
    return values


def fill(text, values, where):
    missing = sorted({m.group(1) for m in PLACEHOLDER.finditer(text) if m.group(1) not in values})
    if missing:
        raise SettingsError("The plugin file %s names the unknown setting(s) %s. Add them to SETTINGS in build.py."
                            % (where, ", ".join(missing)))
    return PLACEHOLDER.sub(lambda m: values[m.group(1)], text)


def derived_values():
    """Values that follow from OPNsense itself. Its syslog writes the lines of a filter in
    Syslog/local/<name>.conf to the folder /var/log/<name>, one file a day, so the folder follows that file name."""
    filters = sorted((SOURCE / "opnsense/service/templates/OPNsense/Syslog/local").glob("*.conf"))
    if len(filters) != 1:
        raise SettingsError("The plugin needs exactly one syslog filter in Syslog/local; it has %d. "
                            "Keep one file there." % len(filters))
    return {"PATH_LOG_DIR": "/var/log/%s" % filters[0].stem}


def collect(values, spng_binary):
    """The files of the package below /usr/local: {path: (bytes, mode)}."""
    values = dict(values, **derived_values())
    files = {}
    for path in sorted(SOURCE.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(SOURCE).as_posix()
        mode = 0o755 if rel in EXECUTABLE else 0o644
        content = fill(path.read_text(encoding="utf-8"), values, rel).encode("utf-8")
        files[fill(rel, values, rel)] = (content, mode)
    files["bin/spng"] = (spng_binary, 0o755)
    return files


def manifest(values, version, files):
    name = values["PACKAGE_NAME"]
    register = "/usr/local/opnsense/scripts/firmware/register.php"
    caches = "rm -f %s %s" % (values["PATH_MENU_CACHE"], values["PATH_ACL_CACHE"])
    service = values["SERVICE_NAME"]
    rc_conf = "/etc/rc.conf.d/" + service
    # pkg sets PKG_UPGRADE=true while it replaces the package: the agent keeps running and its files stay.
    not_upgrade = 'if [ "${PKG_UPGRADE}" != "true" ]; then %s; fi'
    configd = "if [ -f /usr/local/etc/rc.d/configd ]; then /usr/local/etc/rc.d/configd restart; fi"
    ctl = "/usr/local/sbin/configctl"
    return {
        "name": name,
        "origin": "opnsense/" + name,
        "version": version,
        "comment": "Smokeping-ng agent: measures latency and loss from this firewall for a Smokeping-ng server",
        "maintainer": values["PACKAGE_MAINTAINER"],
        "www": values["PACKAGE_WWW"],
        "abi": values["PACKAGE_ABI"],
        "arch": values["PACKAGE_ARCH"],
        "prefix": repo.PREFIX,
        "licenselogic": "single",
        "licenses": ["AGPLv3"],
        "categories": ["net-mgmt"],
        "desc": (PLUGIN / "pkg-descr").read_text(encoding="utf-8").strip(),
        "annotations": {
            "product_email": values["PACKAGE_MAINTAINER"],
            "product_id": name,
            "product_name": name[len("os-"):],
            "product_tier": values["PACKAGE_TIER"],
            "product_version": version,
            "product_website": values["PACKAGE_WWW"],
        },
        "files": {"%s/%s" % (repo.PREFIX, rel): "" for rel in sorted(files)},
        "scripts": {
            "post-install": "\n".join([
                "mkdir -p -m 0700 %s" % os.path.dirname(values["PATH_CONFIG"]),
                configd,
                "if [ -x %s ]; then %s template reload OPNsense/SpngAgent > /dev/null; "
                "%s template reload OPNsense/Syslog > /dev/null; %s syslog restart > /dev/null; fi" % (ctl, ctl, ctl, ctl),
                "if [ -x %s ]; then %s install %s > /dev/null; fi" % (register, register, name),
                caches,
                # After an update the switched-on agent runs the new program file.
                "if grep -q '_enable=\"YES\"' %s 2> /dev/null; then /usr/sbin/service %s restart > /dev/null 2>&1 "
                "|| true; fi" % (rc_conf, service),
            ]),
            "pre-deinstall": not_upgrade % ("/usr/sbin/service %s onestop > /dev/null 2>&1 || true" % service),
            "post-deinstall": "\n".join([
                "if [ -x %s ]; then %s remove %s > /dev/null; fi" % (register, register, name),
                caches,
                # The configuration holds the token; OPNsense keeps the settings in /conf/config.xml.
                not_upgrade % ("rm -f %s %s %s %s; rmdir %s %s 2> /dev/null || true" % (
                    values["PATH_CONFIG"], rc_conf, values["PATH_STATUS"], values["PATH_BUFFER"],
                    os.path.dirname(values["PATH_CONFIG"]), os.path.dirname(values["PATH_BUFFER"]))),
                configd,
            ]),
        },
    }


def load_key(args):
    if args.key:
        return Path(args.key).read_bytes()
    encoded = os.environ.get("SPNG_REPO_KEY_B64", "").strip()
    if encoded:
        try:
            return base64.b64decode(encoded, validate=True)
        except binascii.Error:
            raise SettingsError("SPNG_REPO_KEY_B64 is no valid Base64. Store the PEM key Base64-encoded in one line.")
    return None


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--spng", required=True, type=Path, help="FreeBSD program file spng of the release")
    parser.add_argument("--version", required=True, help="version of the release, for example 0.21.0")
    parser.add_argument("--out", required=True, type=Path, help="folder for the package source")
    parser.add_argument("--conf", type=Path, default=DEFAULT_CONF, help="settings file (NAME=value)")
    parser.add_argument("--key", type=Path, help="private RSA key of the source (PEM)")
    parser.add_argument("--unsigned", action="store_true", help="build without signature, for tests only")
    parser.add_argument("--published-key", type=Path,
                        help="public key the firewalls trust (packaging/opnsense/spng.pub); the key must fit it")
    parser.add_argument("--mtime", type=int, default=int(os.environ.get("SOURCE_DATE_EPOCH", time.time())))
    args = parser.parse_args(argv)
    try:
        if not SEMVER.fullmatch(args.version):
            raise SettingsError("The version %r is not usable: give it like 1.2.3, without a leading v." % args.version)
        values = read_settings(args.conf)
        key = load_key(args)
        if key is None and not args.unsigned:
            raise SettingsError("The package source must be signed: give --key or set SPNG_REPO_KEY_B64. "
                                "Use --unsigned only for tests.")
        if key is not None and args.published_key is not None:
            if repo.public_key(key).strip() != args.published_key.read_bytes().replace(b"\r\n", b"\n").strip():
                raise SettingsError("The signing key does not fit the published public key %s. Firewalls would refuse "
                                    "the source. Put the right key into SPNG_REPO_KEY_B64, or replace %s together "
                                    "with the key." % (args.published_key, args.published_key))
        if not args.spng.is_file():
            raise SettingsError("The program file %s is missing. Give the FreeBSD build of spng with --spng."
                                % args.spng)
        files = collect(values, args.spng.read_bytes())
        compact, data = repo.build_package(files, manifest(values, args.version, files), args.mtime)
        file_name = "%s-%s.pkg" % (values["PACKAGE_NAME"], args.version)
        repo.write_repo(args.out, [(file_name, compact, data)], key, values["REPO_NAME"], values["REPO_URL"],
                        int(values["REPO_PRIORITY"]), values["PACKAGE_NAME"], args.mtime)
    except (SettingsError, OSError, ValueError) as problem:
        print("The OPNsense package was not built: %s" % problem, file=sys.stderr)
        return 1
    print("Built %s (%d bytes) in %s, %s." % (file_name, len(data), args.out, "signed" if key else "unsigned"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
