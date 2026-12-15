"""
Defender-safe hardened release builder for AgyLauncher (Windows amd64, Linux amd64/arm64, macOS amd64/arm64):
  1. Regenerates embedded Win32 icon/manifest COFF (.syso) and fresh split-key SHA-256 CTR string vault.
  2. Stages a temporary Go build tree via tools/stager (Go stdlib go/parser + go/ast + go/format)
     with opaque module name, package paths, filenames, and internal symbol names so .gopclntab /
     reflection tables expose no revealing business package/function/struct names, without ever
     mutating Go string literals, raw strings, rune literals, struct tags, comments, or shadowed
     local variables — while keeping Go stdlib untouched so Windows Defender does not trigger
     garble false positives.
  3. Builds with official `go build -trimpath` for requested target(s):
       --target windows-amd64  (default; also supports legacy positional [output_exe])
       --target linux-amd64
       --target linux-arm64
       --target darwin-amd64
       --target darwin-arm64
       --target all
  4. Executes binary `--self-test` on matching host OS and scans output bytes for zero plaintext leaks.
"""
import argparse
import os
import pathlib
import platform
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent

TARGETS = {
    "windows-amd64": ("windows", "amd64", "AgyLauncher.exe"),
    "linux-amd64": ("linux", "amd64", "agy-launcher-linux-amd64"),
    "linux-arm64": ("linux", "arm64", "agy-launcher-linux-arm64"),
    "darwin-amd64": ("darwin", "amd64", "agy-launcher-darwin-amd64"),
    "darwin-arm64": ("darwin", "arm64", "agy-launcher-darwin-arm64"),
}


def run_step(cmd, cwd, env=None):
    print(">>", " ".join(str(c) for c in cmd))
    res = subprocess.run(cmd, cwd=cwd, env=env, text=True)
    if res.returncode != 0:
        sys.exit(res.returncode)


def stage_source(tmp: pathlib.Path, include_syso: bool) -> None:
    cmd = [
        "go",
        "run",
        "./tools/stager",
        "-src",
        str(ROOT),
        "-dst",
        str(tmp),
    ]
    if include_syso:
        cmd.append("-include-syso")
    # Always run the host Go AST stager with native host GOOS/GOARCH and CGO disabled.
    env = os.environ.copy()
    env["CGO_ENABLED"] = "0"
    env.pop("GOOS", None)
    env.pop("GOARCH", None)
    env.pop("GOARM", None)
    run_step(cmd, cwd=ROOT, env=env)


def can_run_native(goos: str, goarch: str) -> bool:
    host_os = platform.system().lower()
    machine = platform.machine().lower()
    host_arch = "amd64" if machine in ("amd64", "x86_64") else ("arm64" if machine in ("arm64", "aarch64") else machine)
    return host_os == goos and host_arch == goarch


def build_target(target_name: str, out_override: str = "") -> pathlib.Path:
    goos, goarch, default_name = TARGETS[target_name]
    if out_override:
        out_path = pathlib.Path(os.path.abspath(out_override))
    else:
        out_path = ROOT / "dist" / default_name
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path = out_path.resolve()

    tmp = pathlib.Path(tempfile.mkdtemp(prefix=f"agy-{target_name}-"))
    try:
        stage_source(tmp, include_syso=(goos == "windows"))
        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        env["GOOS"] = goos
        env["GOARCH"] = goarch
        ldflags = "-H=windowsgui -s -w -buildid=" if goos == "windows" else "-s -w -buildid="
        run_step(
            ["go", "build", "-trimpath", "-ldflags", ldflags, "-o", str(out_path), "./cmd/main"],
            cwd=tmp,
            env=env,
        )
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    if can_run_native(goos, goarch):
        td = pathlib.Path(tempfile.mkdtemp(prefix="agy-st-"))
        try:
            run_step([str(out_path), "--self-test", "--data-dir", str(td)], cwd=ROOT)
        finally:
            shutil.rmtree(td, ignore_errors=True)

    run_step([sys.executable, str(ROOT / "tools" / "audit_binary.py"), str(out_path)], cwd=ROOT)
    return out_path


def main():
    parser = argparse.ArgumentParser(description="Build hardened AgyLauncher release binaries.")
    parser.add_argument("output", nargs="?", default="", help="Optional output path (single-target mode)")
    parser.add_argument(
        "--target",
        default="windows-amd64",
        choices=["windows-amd64", "linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "all"],
        help="Build target platform (default: windows-amd64)",
    )
    args = parser.parse_args()

    selected = list(TARGETS.keys()) if args.target == "all" else [args.target]
    run_step([sys.executable, str(ROOT / "tools" / "gen_rsrc.py")], cwd=ROOT)
    run_step([sys.executable, str(ROOT / "tools" / "gen_vault.py")], cwd=ROOT)

    for target_name in selected:
        override = args.output if len(selected) == 1 else ""
        build_target(target_name, override)


if __name__ == "__main__":
    main()
