#!/usr/bin/env python3
"""Builds pkg packages and a signed package source for OPNsense without FreeBSD.

The layout follows what "pkg repo" writes for pkg 2.8 (OPNsense 26.7):

    All/<name>-<version>.pkg   package (tar.xz with +COMPACT_MANIFEST, +MANIFEST and the files)
    meta.conf, meta            description of the source
    packagesite.pkg, data.pkg  catalog, each with a file "signature" when signed
    <source>.pub               public key for the firewalls (signed sources only)
    <source>.conf              entry for /usr/local/etc/pkg/repos/
    setup.sh                   adds the source on a firewall (signed sources only)

Signature: RSA PKCS#1 v1.5 with SHA-256 over the SHA-256 hex digest of the catalog file, followed by a null byte,
as "pkg repo" writes it. pkg 1.19 (OPNsense 25.7) and pkg 2.x both accept it, see sign().

This module is a library; packaging/opnsense/build.py uses it.
"""

import hashlib
import io
import json
import tarfile
from pathlib import Path

PREFIX = "/usr/local"
META = (
    'version = 2;\n'
    'packing_format = "txz";\n'
    'manifests = "packagesite.yaml";\n'
    'data = "data";\n'
    'filesite = "files";\n'
    'manifests_archive = "packagesite";\n'
    'filesite_archive = "files";\n'
)
COMPACT_WITHOUT = ("files", "directories", "scripts")


def tar_xz(entries, mtime):
    """entries: list of (name, bytes, mode) -> bytes of a tar.xz with root:wheel as owner."""
    buffer = io.BytesIO()
    with tarfile.open(fileobj=buffer, mode="w:xz", format=tarfile.PAX_FORMAT) as archive:
        for name, content, mode in entries:
            info = tarfile.TarInfo(name)
            info.size = len(content)
            info.mode = mode
            info.uid = info.gid = 0
            info.uname, info.gname = "root", "wheel"
            info.mtime = mtime
            archive.addfile(info, io.BytesIO(content))
    return buffer.getvalue()


def compact_json(data):
    return json.dumps(data, ensure_ascii=False, separators=(",", ":"))


def build_package(files, manifest, mtime):
    """files: {path below /usr/local: (bytes, mode)}. Returns (compact manifest, bytes of the .pkg)."""
    man = dict(manifest)
    man["flatsize"] = sum(len(content) for content, _ in files.values())
    man["files"] = {
        f"{PREFIX}/{rel}": {
            "sum": "1$" + hashlib.sha256(content).hexdigest(),
            "uname": "root",
            "gname": "wheel",
            "perm": f"{mode:04o}",
            "mtime": mtime,
        }
        for rel, (content, mode) in sorted(files.items())
    }
    compact = {k: v for k, v in man.items() if k not in COMPACT_WITHOUT}
    entries = [
        ("+COMPACT_MANIFEST", compact_json(compact).encode("utf-8"), 0o644),
        ("+MANIFEST", compact_json(man).encode("utf-8"), 0o644),
    ]
    for rel, (content, mode) in sorted(files.items()):
        entries.append((f"{PREFIX}/{rel}", content, mode))
    return compact, tar_xz(entries, mtime)


def sign(key_pem, content):
    """Content of the file "signature": RSA PKCS#1 v1.5 / SHA-256 over the SHA-256 hex digest, then a null byte.

    The null byte is part of the format: pkg 1.19 always cuts the signature by one byte when it checks it
    (libpkg/pkg_repo.c, "siglen - 1"), pkg 2.x removes a trailing null byte (libpkg/pkgsign_ossl.c). With the null
    byte both check correctly.
    """
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import padding

    key = serialization.load_pem_private_key(key_pem, password=None)
    digest = hashlib.sha256(content).hexdigest().encode("ascii")
    return key.sign(digest, padding.PKCS1v15(), hashes.SHA256()) + b"\0"


def public_key(key_pem):
    from cryptography.hazmat.primitives import serialization

    key = serialization.load_pem_private_key(key_pem, password=None)
    return key.public_key().public_bytes(serialization.Encoding.PEM, serialization.PublicFormat.SubjectPublicKeyInfo)


def catalog(name, content, key_pem, mtime):
    entries = []
    if key_pem:
        entries.append(("signature", sign(key_pem, content), 0o644))
    entries.append((name, content, 0o644))
    return tar_xz(entries, mtime)


def repo_conf(name, url, priority, signed):
    lines = [f"{name}: {{", f'  url: "{url}",']
    if signed:
        lines += ['  signature_type: "pubkey",', f'  pubkey: "/usr/local/etc/pkg/keys/{name}.pub",']
    lines += [f"  priority: {priority},", "  enabled: yes", "}"]
    return "\n".join(lines) + "\n"


def setup_script(name, url, package, pubkey_pem, priority):
    """POSIX sh script that adds the signed source on a firewall. It carries the public key itself."""
    key = pubkey_pem.decode("ascii").strip()
    conf = repo_conf(name, url, priority, True).rstrip("\n")
    return f"""#!/bin/sh
# Adds the package source "{name}" of Smokeping-ng to this OPNsense firewall. Run it as root:
#
#     fetch -o - {url}/setup.sh | sh
#
# Undo: rm /usr/local/etc/pkg/repos/{name}.conf /usr/local/etc/pkg/keys/{name}.pub; pkg update

set -eu
if [ "$(id -u)" -ne 0 ]; then
    echo "Stopped: this script changes the package sources and needs root. Run it again as root." >&2
    exit 1
fi
if ! command -v pkg >/dev/null 2>&1; then
    echo "Stopped: pkg is missing. This script is meant for OPNsense or FreeBSD." >&2
    exit 1
fi

mkdir -p /usr/local/etc/pkg/keys /usr/local/etc/pkg/repos
cat > "/usr/local/etc/pkg/keys/{name}.pub" <<'KEY'
{key}
KEY
cat > "/usr/local/etc/pkg/repos/{name}.conf" <<'CONF'
{conf}
CONF
chmod 0644 "/usr/local/etc/pkg/keys/{name}.pub" "/usr/local/etc/pkg/repos/{name}.conf"

log="$(mktemp)"
if ! pkg update -f -r "{name}" >"$log" 2>&1 || grep -qi "invalid signature\\|verification failure" "$log"; then
    cat "$log" >&2
    rm -f "$log" "/usr/local/etc/pkg/repos/{name}.conf" "/usr/local/etc/pkg/keys/{name}.pub"
    echo "Stopped: the package source {url} could not be read or its signature does not fit the key." >&2
    echo "The source was removed again. Check that this firewall reaches {url} and run the script once more." >&2
    exit 1
fi
rm -f "$log"
echo "The package source {name} is added."
echo "Now open System > Firmware > Plugins and install {package}."
"""


def write_repo(target, packages, key_pem, name, url, priority, package, mtime):
    """Writes the source to target. packages: list of (file name, compact manifest, bytes of the .pkg)."""
    target = Path(target)
    (target / "All").mkdir(parents=True, exist_ok=True)
    entries = []
    for file_name, compact, data in packages:
        (target / "All" / file_name).write_bytes(data)
        entry = dict(compact)
        entry["sum"] = hashlib.sha256(data).hexdigest()
        entry["path"] = f"All/{file_name}"
        entry["repopath"] = f"All/{file_name}"
        entry["pkgsize"] = len(data)
        entries.append(entry)
    site = ("\n".join(compact_json(e) for e in entries) + "\n").encode("utf-8")
    data = compact_json({"groups": [], "expired_packages": [], "packages": entries}).encode("utf-8")
    (target / "packagesite.pkg").write_bytes(catalog("packagesite.yaml", site, key_pem, mtime))
    (target / "data.pkg").write_bytes(catalog("data", data, key_pem, mtime))
    (target / "meta.conf").write_text(META, encoding="utf-8", newline="\n")
    (target / "meta").write_text(META, encoding="utf-8", newline="\n")
    (target / f"{name}.conf").write_text(repo_conf(name, url, priority, bool(key_pem)), encoding="utf-8", newline="\n")
    if key_pem:
        pub = public_key(key_pem)
        (target / f"{name}.pub").write_bytes(pub)
        (target / "setup.sh").write_text(setup_script(name, url, package, pub, priority), encoding="utf-8", newline="\n")
