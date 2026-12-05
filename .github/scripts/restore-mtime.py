#!/usr/bin/env python3
"""Set each tracked file's mtime to the commit that last changed it.

`go test` caches a result only if every file the test opened still has
the same size and mtime. A fresh checkout stamps every file with the
checkout time, so in CI no package that reads testdata was ever a cache
hit. Commit-derived mtimes are stable across runs and still change
whenever the content does.

The nanosecond part comes from the commit hash, so two commits made in
the same second (a rebase) still give different mtimes. Directories get one
fixed mtime: when a test reads a directory, go hashes every entry's name
and stat, so adding, removing or changing an entry already changes the
hash, and a newest-descendant mtime would only make the repo root (and
every parent of a file the PR touches) a miss on every run.

Needs the full history (actions/checkout with fetch-depth: 0); a file
not found in the history keeps its checkout mtime.

CI only: in a tree with uncommitted edits the edited files would get
their old commit's mtime and could hit stale cached results, so the
script refuses to run on a dirty tree.
"""

import os
import subprocess
import sys

# 2000-01-01T00:00:00Z
DIR_MTIME_NS = 946684800 * 1_000_000_000


def main() -> int:
    dirty = subprocess.run(
        ["git", "status", "--porcelain", "--untracked-files=no"],
        check=True,
        capture_output=True,
        text=True,
    ).stdout
    if dirty:
        print("restore-mtime: tracked files are modified; refusing", file=sys.stderr)
        return 1
    tracked = set(
        subprocess.run(
            ["git", "ls-files", "-z"], check=True, capture_output=True, text=True
        ).stdout.split("\0")
    )
    tracked.discard("")
    log = subprocess.run(
        [
            "git",
            "-c",
            "core.quotepath=off",
            "log",
            "--format=format:\x01%H %ct",
            "--name-only",
            "--no-renames",
            # children before parents, so the first hit is the newest
            "--topo-order",
            # a merge commit (a PR's refs/pull/N/merge checkout) lists
            # what it changes against its first parent: files the PR
            # touches get the merge's fresh stamp, never an older one
            # whose cached result predates the merged content
            "--diff-merges=first-parent",
        ],
        check=True,
        capture_output=True,
        text=True,
    ).stdout

    mtimes = {}
    stamp = None
    for line in log.split("\n"):
        if line.startswith("\x01"):
            sha, secs = line[1:].split(" ")
            stamp = int(secs) * 1_000_000_000 + int(sha[:8], 16) % 1_000_000_000
            continue
        if line and line in tracked and line not in mtimes:
            mtimes[line] = stamp

    dirs = set()
    for path, ns in mtimes.items():
        os.utime(path, ns=(ns, ns), follow_symlinks=False)
        parent = os.path.dirname(path)
        while parent not in dirs:
            dirs.add(parent)
            if not parent:
                break
            parent = os.path.dirname(parent)
    for path in dirs:
        os.utime(path or ".", ns=(DIR_MTIME_NS, DIR_MTIME_NS))

    print(f"restore-mtime: {len(mtimes)}/{len(tracked)} files, {len(dirs)} dirs")
    return 0


if __name__ == "__main__":
    sys.exit(main())
