"""Publish validated Docker archives and promote by immutable registry digest."""
import argparse
import json
import os
import re
import subprocess
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
ARCHES = {"amd64": "amd64", "aarch64": "arm64"}
WORKFLOW = "homeassistant-app.yml"


def run(*args):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE).stdout.strip()


def read_version(root=ROOT):
    manifest = (root / "addon/gosungrow/config.yaml").read_text(encoding="utf-8")
    defaults = (root / "defaults/const.go").read_text(encoding="utf-8")
    version, = re.findall(r"^version:\s*([^\s]+)\s*$", manifest, re.M)
    binary, = re.findall(r'\bBinaryVersion\s*=\s*"([^"]+)"', defaults)
    if not version.startswith(binary) or not re.fullmatch(r"[\w][\w.-]{0,127}", version, re.ASCII):
        raise ValueError(f"Invalid package version {version} for binary {binary}")
    return version


def digest(ref, optional=False):
    result = subprocess.run(["crane", "digest", ref], text=True, capture_output=True)
    if result.returncode:
        # Only an explicit registry manifest miss permits creating a version.
        if optional and "MANIFEST_UNKNOWN:" in result.stderr.strip().split("\n")[-1]:
            return None
        raise RuntimeError(f"Cannot inspect {ref}: {result.stderr}")
    value = result.stdout.strip()
    if not re.fullmatch("sha256:[0-9a-f]{64}", value):
        raise ValueError(f"Invalid digest for {ref}")
    return value


def verify_development_run(commit):
    endpoint = (f"repos/{{owner}}/{{repo}}/actions/workflows/{WORKFLOW}/runs"
                f"?branch=develop&event=push&head_sha={commit}&status=success")
    runs = json.loads(run("gh", "api", endpoint))["workflow_runs"]
    if not any(item["head_sha"] == commit and item["head_branch"] == "develop"
               and item["event"] == "push" and item["conclusion"] == "success"
               for item in runs):
        raise ValueError("No successful development run for this commit")


def parallel(operation, **kwargs):
    """Finish both architectures before the caller starts the next stage."""
    with ThreadPoolExecutor(max_workers=len(ARCHES)) as pool:
        jobs = {arch: pool.submit(operation, arch, **kwargs) for arch in ARCHES}
    results = {}
    for arch, job in jobs.items():
        try:
            results[arch] = job.result()
        except Exception as error:
            raise RuntimeError(f"{operation.__name__} failed for {arch}: {error}") from error
    return results


class Release:
    def __init__(self, owner, version, commit):
        self.version = version
        self.commit = commit
        self.repos = {a: f"ghcr.io/{owner.lower()}/gosungrow-addon-{a}" for a in ARCHES}

    def inspect(self, arch, optional=False):
        repo = self.repos[arch]
        value = digest(f"{repo}:{self.version}", optional)
        if value is None:
            return None
        config = json.loads(run("crane", "config", f"{repo}@{value}"))
        labels = config["config"]["Labels"]
        if (labels.get("org.opencontainers.image.revision") != self.commit
                or labels.get("org.opencontainers.image.version") != self.version
                or config["architecture"] != ARCHES[arch] or config["os"] != "linux"):
            raise ValueError(f"Conflicting image for {arch} version {self.version}")
        return value

    def inspect_all(self, optional=False):
        return parallel(self.inspect, optional=optional)

    def tag(self, images, tag):
        def update(arch):
            run("crane", "tag", f"{self.repos[arch]}@{images[arch]}", tag)

        def verify(arch):
            if digest(f"{self.repos[arch]}:{tag}") != images[arch]:
                raise ValueError(f"Digest mismatch for {arch}:{tag}")

        parallel(update)
        parallel(verify)

    def publish(self):
        existing = self.inspect_all(optional=True)

        def push(arch):
            if existing[arch] is None and self.inspect(arch, optional=True) is None:
                run("crane", "push", f"image-{arch}.tar", f"{self.repos[arch]}:{self.version}")

        parallel(push)
        self.tag(self.inspect_all(), "develop")

    def promote(self):
        verify_development_run(self.commit)
        self.tag(self.inspect_all(), "latest")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["check", "publish", "promote", "version"])
    command = parser.parse_args().command
    version = read_version()
    if command == "version":
        print(version)
        return
    release = Release(os.environ["GITHUB_REPOSITORY_OWNER"], version, os.environ["GITHUB_SHA"])
    if command == "check":
        release.inspect_all(optional=True)
    elif command == "publish":
        release.publish()
    else:
        release.promote()


if __name__ == "__main__":
    main()
