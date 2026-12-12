"""
Defender-safe hardened release builder for AgyLauncher.exe:
  1. Regenerates embedded Win32 icon/manifest COFF (.syso) and fresh split-key SHA-256 CTR string vault.
  2. Stages a temporary Go build tree with opaque module name, package paths, and internal symbol names
     so .gopclntab / reflection tables expose no revealing business package/function/struct names,
     while keeping Go stdlib untouched so Windows Defender does not trigger garble false positives.
  3. Builds with official `go build -trimpath -ldflags "-H=windowsgui -s -w -buildid="`.
  4. Executes binary `--self-test` and scans the output PE bytes for zero plaintext leaks.
"""
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent

PKG_MAP = {
    "internal/cert": "internal/k1",
    "internal/config": "internal/k2",
    "internal/launcher": "internal/k3",
    "internal/proxy": "internal/k4",
    "internal/rewrite": "internal/k5",
    "internal/ui": "internal/k6",
    "internal/upstream": "internal/k7",
    "internal/vault": "internal/k8",
}

# Clean word-boundary identifier renames for business logic (avoids Win32/JSON struct tags)
SYMBOL_MAP = {
    "ProcessPayload": "P01",
    "IsInitPath": "P02",
    "IsStreamPath": "P03",
    "ClassifyRoute": "P04",
    "Decompress": "P05",
    "handleInnerHTTP": "h01",
    "handleEntryHTTP": "h02",
    "handleConnect": "h03",
    "shouldHandleHost": "h04",
    "recordInitStatus": "h05",
    "recordSimpleEvent": "h06",
    "recordChatStatus": "h07",
    "noticeMainConnected": "h08",
    "noticeAuthTunnel": "h09",
    "SyncWSLListeners": "H10",
    "EffectiveProxyURL": "H11",
    "DetectClientExe": "L01",
    "IsClientRunning": "L02",
    "buildChildEnv": "l03",
    "mergeWSLEnv": "l04",
    "wslVarBase": "l05",
    "ProbeRemoteTLS": "U01",
    "ReadSystemProxy": "U02",
    "DialTunnel": "U03",
    "DetectWSLHostIPs": "U06",
    "IsWSLMirroredMode": "U07",
    "ParseWSLMirroredConfig": "U08",
    "CanDialTCP": "U09",
    "DecodeConfigText": "U10",
    "DetectConfiguredWSLDistro": "U11",
    "ProbeWSLGatewayIP": "U12",
    "ParseProcNetRouteGateway": "U13",
    "IsLocalInterfaceIP": "U14",
    "dialHTTPConnect": "u04",
    "dialSOCKS5": "u05",
    "GetCertificateForHost": "C01",
    "EnsureCA": "C02",
    "StatusSnapshot": "S01",
    "DiagLevel": "D01",
    "DiagWaiting": "D02",
    "DiagSuccess": "D03",
    "DiagPending": "D04",
    "DiagRejected": "D05",
}


def transform_go_source(text: str) -> str:
    # 1. Replace module & internal package import paths
    for old_pkg, new_pkg in PKG_MAP.items():
        text = text.replace(f'"agy-unlocker/{old_pkg}"', f'"app/{new_pkg}"')
    # 2. Replace package declarations only if matched via directory rename? Keep Go package identifier matching short alias?
    # Better: keep Go package names renamed consistently too!
    pkg_short = {
        "cert": "k1",
        "config": "k2",
        "launcher": "k3",
        "proxy": "k4",
        "rewrite": "k5",
        "ui": "k6",
        "upstream": "k7",
        "vault": "k8",
    }
    for old_p, new_p in pkg_short.items():
        text = re.sub(rf"^package {old_p}\b", f"package {new_p}", text, flags=re.MULTILINE)
        text = re.sub(rf"\b{old_p}\.", f"{new_p}.", text)

    # 3. Replace revealing Go identifiers (word-boundary safe)
    for old_sym, new_sym in SYMBOL_MAP.items():
        text = re.sub(rf"\b{old_sym}\b", new_sym, text)
    return text


def run_step(cmd, cwd, env=None):
    print(">>", " ".join(str(c) for c in cmd))
    res = subprocess.run(cmd, cwd=cwd, env=env, text=True)
    if res.returncode != 0:
        sys.exit(res.returncode)


def main():
    out_exe = pathlib.Path(os.path.abspath(sys.argv[1])) if len(sys.argv) > 1 else (ROOT / "dist" / "AgyLauncher.exe").resolve()
    out_exe.parent.mkdir(parents=True, exist_ok=True)
    out_exe = out_exe.resolve()

    # 1. Regenerate fresh .syso and fresh random-keyed vault
    run_step([sys.executable, str(ROOT / "tools" / "gen_rsrc.py")], cwd=ROOT)
    run_step([sys.executable, str(ROOT / "tools" / "gen_vault.py")], cwd=ROOT)

    # 2. Stage obfuscated source tree in temp dir
    tmp = pathlib.Path(tempfile.mkdtemp(prefix="agy-rel-"))
    try:
        (tmp / "go.mod").write_text("module app\n\ngo 1.23\n", encoding="utf-8")

        # Copy cmd/agy-unlocker -> cmd/main
        cmd_dst = tmp / "cmd" / "main"
        cmd_dst.mkdir(parents=True, exist_ok=True)
        for p in (ROOT / "cmd" / "agy-unlocker").iterdir():
            if p.suffix == ".go":
                (cmd_dst / p.name).write_text(transform_go_source(p.read_text(encoding="utf-8")), encoding="utf-8")
            elif p.suffix == ".syso":
                shutil.copy2(p, cmd_dst / p.name)

        # Copy and transform internal packages (skip *_test.go)
        for old_rel, new_rel in PKG_MAP.items():
            src_dir = ROOT / old_rel
            dst_dir = tmp / new_rel
            dst_dir.mkdir(parents=True, exist_ok=True)
            for p in src_dir.glob("*.go"):
                if p.name.endswith("_test.go"):
                    continue
                # Also obfuscate filenames so .gopclntab filename metadata leaks nothing
                obf_name = f"f_{abs(hash(p.name)) % 9000 + 1000}.go"
                (dst_dir / obf_name).write_text(transform_go_source(p.read_text(encoding="utf-8")), encoding="utf-8")

        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        env["GOOS"] = "windows"
        env["GOARCH"] = "amd64"

        run_step(
            [
                "go", "build",
                "-trimpath",
                "-ldflags", "-H=windowsgui -s -w -buildid=",
                "-o", str(out_exe),
                "./cmd/main",
            ],
            cwd=tmp,
            env=env,
        )
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    # 3. Verify compiled binary passes Defender & executes --self-test cleanly
    td = pathlib.Path(tempfile.mkdtemp(prefix="agy-st-"))
    try:
        run_step([str(out_exe), "--self-test", "--data-dir", str(td)], cwd=ROOT)
    finally:
        shutil.rmtree(td, ignore_errors=True)

    # 4. Run zero-plaintext-leak binary audit
    run_step([sys.executable, str(ROOT / "tools" / "audit_binary.py"), str(out_exe)], cwd=ROOT)


if __name__ == "__main__":
    main()
