"""Run the pinned official implementations in a bounded, networkless container."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from datetime import datetime, timezone

IMAGE = "r-base@sha256:c84d2d97cb9c4d895b219d83a5fd480302a6ad0d2fd449f3cda7978583909a02"
REVISIONS = {
    "anthro": "b776d8a12b1c97369c748b561159fd2ec4f4db58",
    "anthroplus": "7cfcdb39026e9a55de55732bc3cf14c82261bcf7",
}


def run(args):
    return subprocess.check_output(args, text=True).strip()


def digest(data):
    return hashlib.sha256(data).hexdigest()


def verified(root, revision):
    def git(*args):
        return run(["git", "-C", str(root), *args])
    if git("rev-parse", "HEAD") != revision or git("status", "--porcelain=v1", "--untracked-files=all"):
        raise RuntimeError("Oracle must be a clean checkout of " + revision)
    files = git("ls-files", "R", "DESCRIPTION", "LICENSE.md").splitlines()
    hashes = {}
    for name in files:
        raw = (root / name).read_bytes()
        pinned = subprocess.check_output(["git", "-C", str(root), "show", revision + ":" + name])
        if raw != pinned:
            raise RuntimeError("Oracle working-tree mismatch: " + name)
        hashes[name] = digest(raw)
    return {"revision": revision, "tree": git("rev-parse", "HEAD^{tree}"), "clean": True, "files_sha256": hashes}


if len(sys.argv) != 3:
    raise SystemExit("usage: generate_oracle.py /path/to/anthro /path/to/anthroplus")
roots = {name: Path(path).resolve() for name, path in zip(REVISIONS, sys.argv[1:])}
sources = {name: verified(roots[name], revision) for name, revision in REVISIONS.items()}
here = Path(__file__).resolve().parent
out = Path(tempfile.mkdtemp(prefix="recipie-65-oracle-"))
name = "recipie-65-oracle-" + datetime.now(timezone.utc).strftime("%Y%m%d%H%M%S")
command = ["docker", "run", "--name", name, "--label", "ao.session=" + os.environ.get("AO_SESSION_ID", "recipie-65"),
           "--network", "none", "--cpus", "1", "--memory", "768m", "--memory-swap", "768m", "--pids-limit", "128",
           "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", f"{os.getuid()}:{os.getgid()}",
           "--tmpfs", "/tmp:rw,size=64m", "-v", str(here) + ":/work:ro", "-v", str(out) + ":/out"]
for package, root in roots.items():
    command += ["-v", str(root) + ":/" + package + ":ro", "-e", "WHO_" + package.upper() + "_REVISION=" + REVISIONS[package]]
command += [IMAGE, "Rscript", "/work/generate.R", "/anthro", "/out/official-vectors.csv", "/anthroplus"]
stdout = run(command)
for package in roots:
    if verified(roots[package], REVISIONS[package]) != sources[package]:
        raise RuntimeError("Oracle source changed during execution")
state = json.loads(run(["docker", "inspect", name]))[0]
if state["State"]["Running"] or state["State"]["ExitCode"] != 0:
    raise RuntimeError("Oracle did not complete successfully")
vector = (out / "official-vectors.csv").read_bytes()
receipt = {"kind": "fresh synthetic upstream-oracle output, not published survey output",
           "generated_at": datetime.now(timezone.utc).isoformat(), "image": IMAGE,
           "image_id": state["Image"], "runtime": stdout, "sources": sources,
           "generator_sha256": digest((here / "generate.R").read_bytes()),
           "wrapper_sha256": digest(Path(__file__).read_bytes()), "output_sha256": digest(vector),
           "container": name, "exit_code": 0, "network": "none", "cpus": 1, "memory_bytes": 805306368}
shutil.copyfile(out / "official-vectors.csv", here / "official-vectors.csv")
(here / "oracle-receipt.json").write_text(json.dumps(receipt, indent=2) + "\n")
print(json.dumps({"output_sha256": receipt["output_sha256"], "runtime": stdout, "container": name}))
