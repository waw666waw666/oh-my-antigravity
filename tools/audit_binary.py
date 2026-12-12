"""Scans compiled executable bytes to verify zero plaintext leakage of sensitive strings/symbols."""
import os
import pathlib
import sys

FORBIDDEN = [
    b"daily-cloudcode-pa",
    b"cloudcode-pa",
    b"aicode.googleapis.com",
    b"loadCodeAssist",
    b"onboardUser",
    b"fetchAvailableModels",
    b"streamGenerateContent",
    b"ineligibleTiers",
    b"allowedTiers",
    b"currentTier",
    b"cloudaicompanionProject",
    b"free-tier",
    b"AGY_LLM_GATEWAY_PROXY_URL",
    b"AGY_CA_CERT",
    b"AGY_PROXY_STRICT_SSL",
    b"USE_AICODE",
    b"agy-unlocker",
    b"internal/proxy",
    b"internal/rewrite",
    b"internal/vault",
    b"internal/launcher",
    b"ProcessPayload",
    b"IsInitPath",
    b"DetectClientExe",
    b"buildChildEnv",
    b"handleInnerHTTP",
    b"shouldHandleHost",
    b"wsl_state.json",
    b"ANTIGRAVITY_WSL_DISTRO",
]

cur_user = os.environ.get("USERNAME", "").strip()
if len(cur_user) >= 4:
    FORBIDDEN.append(cur_user.encode("ascii", errors="ignore"))

target = pathlib.Path(sys.argv[1])
data = target.read_bytes()
leaks = [s.decode("ascii") for s in FORBIDDEN if s in data]
print(f"BINARY: {target} ({len(data)} bytes)")
print(f"FORBIDDEN_CHECKED: {len(FORBIDDEN)}  LEAKS: {len(leaks)}")
if leaks:
    print("LEAKED:", leaks)
    sys.exit(1)
print("ZERO_PLAINTEXT_LEAKS_OK")
