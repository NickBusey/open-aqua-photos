#!/usr/bin/env python3
"""Build and stage a frame-manager release for the desktop app to install."""

from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile


def main():
    repo = Path(__file__).resolve().parent.parent
    manager = repo / "frame-manager"
    frontend = manager / "frontend"
    build = manager / "bin"
    build.mkdir(exist_ok=True)
    version = json.loads((frontend / "package.json").read_text())["version"]
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=repo, text=True).strip()
    dirty = bool(subprocess.check_output(["git", "status", "--porcelain"], cwd=repo).strip())
    subprocess.run(["npm", "run", "build"], cwd=frontend, check=True)
    built_at = datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
    with tempfile.TemporaryDirectory(dir=build) as temp:
        binary = Path(temp) / "aqua-frame-manager"
        manifest = Path(temp) / "release.json"
        flags = f"-s -w -X main.releaseVersion={version} -X main.releaseBuiltAt={built_at}"
        subprocess.run(["go", "build", "-trimpath", "-buildvcs=true", "-ldflags", flags, "-o", str(binary), "."],
                       cwd=manager, env={**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": "arm64"}, check=True)
        if subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=repo, text=True).strip() != commit:
            raise SystemExit("The Git commit changed during the build. Build the release again.")
        manifest.write_text(json.dumps({
            "version": version, "commit": commit, "builtAt": built_at, "dirty": dirty,
            "sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
        }, indent=2) + "\n")
        os.replace(binary, build / binary.name)
        os.replace(manifest, build / manifest.name)
    print(f"Staged manager {version} ({commit[:12]}) built at {built_at}.")


if __name__ == "__main__":
    main()
