"""Read or prepare GoSungrow package versions locally."""
import argparse
import re
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
NUMBER = r"(?:0|[1-9][0-9]*)"
PRODUCT = rf"{NUMBER}\.{NUMBER}\.{NUMBER}"
PACKAGE = re.compile(rf"({PRODUCT})(?:-dev\.([1-9][0-9]*))?")
MANIFEST = re.compile(r"""^version:[ \t]*(["']?)(?P<value>[^'"\s]+)\1(?:[ \t]+#.*)?[ \t]*\r?$""", re.M)
BINARY = re.compile(r'^[ \t]*BinaryVersion[ \t]*=[ \t]*"(?P<value>[^"]+)"', re.M)


@dataclass(frozen=True)
class Version:
    product: str
    revision: int | None = None

    @property
    def package(self):
        return self.product if self.revision is None else f"{self.product}-dev.{self.revision}"

    @classmethod
    def parse(cls, package):
        match = PACKAGE.fullmatch(package)
        if not match or len(package) > 128:
            raise ValueError(f"Invalid package version: {package}")
        product, revision = match.groups()
        return cls(product, int(revision) if revision else None)

    def advance(self, command, target=None):
        if command == "start":
            if not target or not re.fullmatch(PRODUCT, target):
                raise ValueError("Specify a product version in MAJOR.MINOR.PATCH format")
            if tuple(map(int, target.split("."))) <= tuple(map(int, self.product.split("."))):
                raise ValueError(f"Product version must be newer than {self.product}")
            return Version.parse(f"{target}-dev.1")
        if self.revision is None or command not in ("dev", "stable"):
            raise ValueError("Expected dev or stable during an active development cycle")
        if command == "stable":
            return Version(self.product)
        return Version.parse(f"{self.product}-dev.{self.revision + 1}")


def read_field(path, pattern):
    text = path.read_bytes().decode("utf-8")
    matches = list(pattern.finditer(text))
    if len(matches) != 1:
        raise ValueError(f"Expected exactly one version field in {path}")
    return text, matches[0]


def version(root=ROOT, command=None, target=None):
    manifest = root / "addon/gosungrow/config.yaml"
    defaults = root / "defaults/const.go"
    yaml, app = read_field(manifest, MANIFEST)
    go, binary = read_field(defaults, BINARY)
    current = Version.parse(app["value"])
    if binary["value"] != current.product:
        raise ValueError(f"Package {current.package} does not match binary {binary['value']}")
    if command is None:
        return current

    updated = current.advance(command, target)

    def replace(text, match, value):
        start, end = match.span("value")
        return (text[:start] + value + text[end:]).encode("utf-8")

    # Stage both replacements before changing either file.
    package_bytes = replace(yaml, app, updated.package)
    if updated.product != current.product:
        defaults.write_bytes(replace(go, binary, updated.product))
    try:
        manifest.write_bytes(package_bytes)
    except OSError:
        if updated.product != current.product:
            defaults.write_bytes(go.encode("utf-8"))
        raise
    return updated


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command")
    commands.add_parser("start", help="Start a newer product version").add_argument("target")
    commands.add_parser("dev", help="Increment the development revision")
    commands.add_parser("stable", help="Prepare the final package")
    args = parser.parse_args()
    try:
        result = version(command=args.command, target=getattr(args, "target", None))
    except (ValueError, OSError) as error:
        parser.error(str(error))
    print(f"Product version: {result.product}")
    print(f"Package version: {result.package}")
    print("Channel:", "development" if result.revision else "stable")
    print("Revision:", result.revision or "-")


if __name__ == "__main__":
    main()
