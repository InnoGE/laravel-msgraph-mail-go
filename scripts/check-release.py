#!/usr/bin/env python3
"""Reject every release except v0.1.0 followed by consecutive patch releases."""

import re
import subprocess
import sys


def next_version(tags):
    versions = []
    for tag in tags:
        match = re.fullmatch(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", tag)
        if not match:
            raise ValueError(f"Unexpected existing tag {tag!r}, review it before releasing")
        version = tuple(map(int, match.groups()))
        if version[:2] != (0, 1):
            raise ValueError(f"Existing tag {tag!r} violates the v0.1.x policy")
        versions.append(version)
    return f"v0.1.{max(version[2] for version in versions) + 1}" if versions else "v0.1.0"


if __name__ == "__main__":
    tags = subprocess.check_output(["git", "tag", "--list"], text=True).splitlines()
    try:
        expected = next_version(tags)
    except ValueError as error:
        raise SystemExit(str(error))
    if len(sys.argv) != 2 or sys.argv[1] != expected:
        raise SystemExit(f"The only allowed next release is {expected}")
    print(f"Allowed release: {expected}")
