"""Regenerate the stock resource hashes before release from a full checkout."""
import hashlib
import json
from pathlib import Path
import subprocess


def git(*args):
    return subprocess.check_output(["git", *args])


def digest(data):
    if b"\0" not in data:
        data = data.replace(b"\r\n", b"\n")
    return hashlib.sha256(data).hexdigest()


paths = ["static", "views", "conf/lang", "conf/app.conf.example", "lib/jieba", "lib/time/zoneinfo.zip"]
history = {}
for ref in [*git("tag", "--list", "v2.*").decode().splitlines(), "5863e0b", "6ef419a", "237af61", "432ec85", "83bf133"]:
    for entry in git("ls-tree", "-rz", ref, "--", *paths).split(b"\0"):
        if not entry:
            continue
        meta, name = entry.split(b"\t", 1)
        path = name.decode()
        if Path(path).is_file():
            history.setdefault(path, set()).add(meta.split()[2])

# Only differing stock versions are needed. Unknown bytes always belong to the operator.
known = {}
with subprocess.Popen(["git", "cat-file", "--batch"], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as proc:
    for path, blobs in sorted(history.items()):
        hashes = set()
        for blob in sorted(blobs):
            proc.stdin.write(blob + b"\n")
            proc.stdin.flush()
            size = int(proc.stdout.readline().split()[2])
            hashes.add(digest(proc.stdout.read(size)))
            assert proc.stdout.read(1) == b"\n"
        hashes.discard(digest(Path(path).read_bytes()))
        if hashes:
            known[path] = sorted(hashes)
    proc.stdin.close()

Path("internal/upgrade/stock.json").write_bytes((json.dumps(known, indent=2) + "\n").encode())
