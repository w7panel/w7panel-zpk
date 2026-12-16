#!/usr/bin/env python3
"""Run centralized tests without changing production package directories."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
MODULES = {"root": ".", "cli": "cli", "tradition-plugin": "modules/tradition-plugin"}
SKIP_DIRS = {".git", "node_modules", "dist", "builder", "bin", "runtime", "tests", "__pycache__", ".cache"}
SKIP_SUFFIXES = {".pem", ".db", ".tgz", ".zip", ".log"}


def snapshot(destination):
    # Copy current tracked AND untracked sources, including unsaved-to-Git changes.
    names = subprocess.check_output(
        ["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"], cwd=ROOT
    ).decode().split("\0")
    for name in set(names) - {""}:
        relative = Path(name)
        source = ROOT / relative
        if (any(part in SKIP_DIRS for part in relative.parts)
                or source.suffix in SKIP_SUFFIXES or not source.is_file()
                or source.is_symlink()):
            continue
        target = destination / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, target)
    for test_root, prefix in [(ROOT / "tests/go/_packages", Path(".")),
                              *[(ROOT / module / "tests/go/_packages", Path(module))
                                for module in ("modules/document", "modules/tradition-plugin")]]:
        for source in test_root.rglob("*"):
            if source.is_file():
                target = destination / prefix / source.relative_to(test_root)
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(source, target)
    for source in (ROOT / "tests/helm").rglob("*.yaml"):
        target = destination / source.relative_to(ROOT / "tests/helm")
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, target)


def go_tests(module, arguments):
    # Physical copies retain package-private access, cwd, embeds and runtime.Caller.
    # Never hard-link: a test writing a fixture must not modify the real checkout.
    with tempfile.TemporaryDirectory(prefix="zpk-tests-") as directory:
        workspace = Path(directory)
        snapshot(workspace)
        selected = MODULES if module == "all" else [module]
        status = 0
        for name in selected:
            print(f"Running Go tests: {name}", flush=True)
            result = subprocess.run(["go", "test", *(arguments or ["./...", "-count=1"])],
                                    cwd=workspace / MODULES[name])
            status = result.returncode or status
        return status


def ui_tests(suite, arguments):
    suites = ["ui", "document-ui"] if suite == "all" else [suite]
    status = 0
    for name in suites:
        package = ROOT / ("ui" if name == "ui" else "modules/document/ui")
        env = os.environ.copy()
        env["NODE_PATH"] = os.pathsep.join(filter(None, [str(package / "node_modules"), env.get("NODE_PATH", "")]))
        test_root = ROOT / ("ui/tests" if name == "ui" else "modules/document/ui/tests")
        files = sorted(test_root.glob("*.test.cjs"))
        print(f"Running Node tests: {name} ({len(files)} files)", flush=True)
        result = subprocess.run(["node", "--test", *arguments, *map(str, files)], cwd=package, env=env)
        status = result.returncode or status
    return status


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("kind", choices=["go", "ui", "all"])
    parser.add_argument("--module", choices=[*MODULES, "all"], default="all")
    parser.add_argument("--suite", choices=["ui", "document-ui", "all"], default="all")
    # Everything following -- is passed to go test / node --test.
    argv = sys.argv[1:]
    split = argv.index("--") if "--" in argv else len(argv)
    args = parser.parse_args(argv[:split])
    extra = argv[split + 1:]
    status = 0
    if args.kind in ("go", "all"):
        status = go_tests(args.module, extra)
    if args.kind in ("ui", "all"):
        status = ui_tests(args.suite, extra) or status
    return status


if __name__ == "__main__":
    sys.exit(main())
