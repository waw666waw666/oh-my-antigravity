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
import stat
import subprocess
import sys
import tempfile
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
APP_VERSION = "2.4.1"

TARGETS = {
    "windows-amd64": ("windows", "amd64", "AgyLauncher.exe"),
    "linux-amd64": ("linux", "amd64", "agy-launcher-linux-amd64"),
    "linux-arm64": ("linux", "arm64", "agy-launcher-linux-arm64"),
    "darwin-amd64": ("darwin", "amd64", "AgyLauncher-darwin-amd64.zip"),
    "darwin-arm64": ("darwin", "arm64", "AgyLauncher-darwin-arm64.zip"),
}

MACOS_INFO_PLIST = f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleDisplayName</key>
  <string>Antigravity 启动助手</string>
  <key>CFBundleExecutable</key>
  <string>agy-launcher</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon.icns</string>
  <key>CFBundleIdentifier</key>
  <string>com.ohmyantigravity.launcher</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>AgyLauncher</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>{APP_VERSION}</string>
  <key>CFBundleVersion</key>
  <string>{APP_VERSION}</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
""".encode("utf-8")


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


def package_macos_app_zip(binary_path: pathlib.Path, zip_path: pathlib.Path, icns_bytes: bytes) -> None:
    """Package a relocatable macOS AgyLauncher.app inside a Unix-permission-preserving ZIP."""
    bin_bytes = binary_path.read_bytes()
    fixed_dt = (2026, 1, 1, 0, 0, 0)

    def add_dir(zf: zipfile.ZipFile, arcname: str) -> None:
        zi = zipfile.ZipInfo(arcname, date_time=fixed_dt)
        zi.create_system = 3  # Unix (required so macOS Archive Utility preserves mode bits)
        zi.external_attr = ((stat.S_IFDIR | 0o755) << 16) | 0x10
        zi.compress_type = zipfile.ZIP_STORED
        zf.writestr(zi, b"")

    def add_file(zf: zipfile.ZipFile, arcname: str, data: bytes, mode: int) -> None:
        zi = zipfile.ZipInfo(arcname, date_time=fixed_dt)
        zi.create_system = 3  # Unix
        zi.external_attr = (stat.S_IFREG | mode) << 16
        zi.compress_type = zipfile.ZIP_DEFLATED
        zf.writestr(zi, data)

    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
        for d in (
            "AgyLauncher.app/",
            "AgyLauncher.app/Contents/",
            "AgyLauncher.app/Contents/MacOS/",
            "AgyLauncher.app/Contents/Resources/",
        ):
            add_dir(zf, d)
        add_file(zf, "AgyLauncher.app/Contents/Info.plist", MACOS_INFO_PLIST, 0o644)
        add_file(zf, "AgyLauncher.app/Contents/Resources/AppIcon.icns", icns_bytes, 0o644)
        add_file(zf, "AgyLauncher.app/Contents/MacOS/agy-launcher", bin_bytes, 0o755)

    # Verify Unix metadata & bundle integrity immediately.
    with zipfile.ZipFile(zip_path, "r") as zf:
        bin_info = zf.getinfo("AgyLauncher.app/Contents/MacOS/agy-launcher")
        mode = (bin_info.external_attr >> 16) & 0o777
        if bin_info.create_system != 3 or mode != 0o755:
            raise RuntimeError(f"invalid macOS zip executable attrs: system={bin_info.create_system} mode={oct(mode)}")
        plist_data = zf.read("AgyLauncher.app/Contents/Info.plist")
        if b"<string>agy-launcher</string>" not in plist_data:
            raise RuntimeError("invalid Info.plist inside macOS zip")
        icns_data = zf.read("AgyLauncher.app/Contents/Resources/AppIcon.icns")
        if not (icns_data.startswith(b"icns") and b"ic08" in icns_data and b"ic09" in icns_data):
            raise RuntimeError("invalid AppIcon.icns inside macOS zip")

    print(f"MACOS_APP_ZIP_OK: {zip_path} ({zip_path.stat().st_size} bytes)")


def build_target(target_name: str, out_override: str = "", macos_icns: bytes = b"") -> pathlib.Path:
    goos, goarch, default_name = TARGETS[target_name]
    if out_override:
        out_path = pathlib.Path(os.path.abspath(out_override))
    else:
        out_path = ROOT / "dist" / default_name
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path = out_path.resolve()

    pack_macos_zip = goos == "darwin" and out_path.suffix.lower() == ".zip"
    tmp = pathlib.Path(tempfile.mkdtemp(prefix=f"agy-{target_name}-"))
    try:
        stage_source(tmp, include_syso=(goos == "windows"))
        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        env["GOOS"] = goos
        env["GOARCH"] = goarch
        ldflags = "-H=windowsgui -s -w -buildid=" if goos == "windows" else "-s -w -buildid="
        bin_out = (tmp / "agy-launcher") if pack_macos_zip else out_path
        run_step(
            ["go", "build", "-trimpath", "-ldflags", ldflags, "-o", str(bin_out), "./cmd/main"],
            cwd=tmp,
            env=env,
        )

        if can_run_native(goos, goarch):
            td = pathlib.Path(tempfile.mkdtemp(prefix="agy-st-"))
            try:
                run_step([str(bin_out), "--self-test", "--data-dir", str(td)], cwd=ROOT)
            finally:
                shutil.rmtree(td, ignore_errors=True)

        run_step([sys.executable, str(ROOT / "tools" / "audit_binary.py"), str(bin_out)], cwd=ROOT)

        if pack_macos_zip:
            package_macos_app_zip(bin_out, out_path, macos_icns)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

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

    macos_icns = b""
    if any(TARGETS[t][0] == "darwin" for t in selected):
        sys.path.insert(0, str(ROOT / "tools"))
        import gen_rsrc

        macos_icns = gen_rsrc.build_macos_icns(ROOT / "assets" / "logo.png")

    for target_name in selected:
        override = args.output if len(selected) == 1 else ""
        build_target(target_name, override, macos_icns=macos_icns)


if __name__ == "__main__":
    main()
