"""
Generates internal/vault/vault.go containing compile-time encrypted sensitive strings
(domains, RPC path fragments, JSON keys, environment variable names).
Uses a fresh random 32-byte key + 16-byte IV per build with AES-256-CTR (using pure
Python stdlib or symmetric ChaCha-like/XOR+split-key stream; here we use an invertible
multi-round SHA-256 CTR stream matching Go crypto/sha256 with split runtime key shares
so zero external Python packages are needed and Go needs zero extra deps).
"""
import hashlib
import os
import pathlib
import struct

SECRETS = {
    "HostPrimary":     "daily-cloudcode-pa.googleapis.com",
    "HostFallback":    "cloudcode-pa.googleapis.com",
    "RpcLoad":         "loadCodeAssist",
    "RpcOnboard":      "onboardUser",
    "RpcModels":       "fetchAvailableModels",
    "RpcUserInfo":     "fetchUserInfo",
    "RpcStream":       "streamGenerateContent",
    "RpcGen":          "generateContent",
    "KeyCurrentTier":  "currentTier",
    "KeyAllowed":      "allowedTiers",
    "KeyIneligible":   "ineligibleTiers",
    "KeyProject":      "cloudaicompanionProject",
    "KeyTierId":       "tierId",
    "KeyId":           "id",
    "KeyName":         "name",
    "KeyIsDefault":    "isDefault",
    "ValFreeTier":     "free-tier",
    "ValBrandName":    "Antigravity",
    "EnvProxy":        "AGY_LLM_GATEWAY_PROXY_URL",
    "EnvCA":           "AGY_CA_CERT",
    "EnvStrictSSL":    "AGY_PROXY_STRICT_SSL",
    "EnvNoAICode":     "USE_AICODE",
    "EnvNoProxy":      "NO_PROXY",
    "ValNoProxy":      "localhost,127.0.0.1,::1",
    "ClientExeName":   "Antigravity.exe",
    "ClientDirName":   "Antigravity",
    "ClientLockName":  "lockfile",
    "ClientLinuxBin":  "antigravity",
    "ClientLinuxLock": "SingletonLock",
    "WSLStateFile":    "wsl_state.json",
    "EnvWSLDistro":    "ANTIGRAVITY_WSL_DISTRO",
}


def keystream(key: bytes, nonce: bytes, length: int) -> bytes:
    out = bytearray()
    ctr = 0
    while len(out) < length:
        h = hashlib.sha256(key + nonce + struct.pack("<I", ctr)).digest()
        out.extend(h)
        ctr += 1
    return bytes(out[:length])


def go_bytes(data: bytes) -> str:
    return "[]byte{" + ", ".join(f"0x{b:02x}" for b in data) + "}"


def main():
    root = pathlib.Path(__file__).resolve().parent.parent
    out_dir = root / "internal" / "vault"
    out_dir.mkdir(parents=True, exist_ok=True)

    # Split 32-byte master key into two XOR shares + salt so master key never sits contiguously in .rdata
    share_a = os.urandom(32)
    share_b = os.urandom(32)
    master = bytes(a ^ b for a, b in zip(share_a, share_b))

    lines = [
        "package vault",
        "",
        "import (",
        '\t"crypto/sha256"',
        '\t"encoding/binary"',
        '\t"sync"',
        ")",
        "",
        "type entry struct {",
        "\tnonce []byte",
        "\tciph  []byte",
        "}",
        "",
        "var (",
        f"\tkA = {go_bytes(share_a)}",
        f"\tkB = {go_bytes(share_b)}",
        "\tcacheMu sync.RWMutex",
        "\tcache   = make(map[int]string)",
        ")",
        "",
        "const (",
    ]

    names = list(SECRETS.keys())
    for idx, name in enumerate(names):
        lines.append(f"\tK{name} = {idx}")
    lines.append(")")
    lines.append("")
    lines.append("var table = [...]entry{")

    for name in names:
        pt = SECRETS[name].encode("utf-8")
        nonce = os.urandom(12)
        ks = keystream(master, nonce, len(pt))
        ct = bytes(p ^ k for p, k in zip(pt, ks))
        lines.append(f"\t{{nonce: {go_bytes(nonce)}, ciph: {go_bytes(ct)}}},")

    lines.extend([
        "}",
        "",
        "// S decrypts and caches vault string id at runtime.",
        "func S(id int) string {",
        "\tcacheMu.RLock()",
        "\tif v, ok := cache[id]; ok {",
        "\t\tcacheMu.RUnlock()",
        "\t\treturn v",
        "\t}",
        "\tcacheMu.RUnlock()",
        "",
        "\te := table[id]",
        "\tkey := make([]byte, 32)",
        "\tfor i := 0; i < 32; i++ {",
        "\t\tkey[i] = kA[i] ^ kB[i]",
        "\t}",
        "\tout := make([]byte, len(e.ciph))",
        "\tvar ctr uint32",
        "\tpos := 0",
        "\tvar ctrBuf [4]byte",
        "\tfor pos < len(e.ciph) {",
        "\t\tbinary.LittleEndian.PutUint32(ctrBuf[:], ctr)",
        "\t\th := sha256.New()",
        "\t\th.Write(key)",
        "\t\th.Write(e.nonce)",
        "\t\th.Write(ctrBuf[:])",
        "\t\tsum := h.Sum(nil)",
        "\t\tfor j := 0; j < len(sum) && pos < len(e.ciph); j++ {",
        "\t\t\tout[pos] = e.ciph[pos] ^ sum[j]",
        "\t\t\tpos++",
        "\t\t}",
        "\t\tctr++",
        "\t}",
        "\tval := string(out)",
        "\tcacheMu.Lock()",
        "\tcache[id] = val",
        "\tcacheMu.Unlock()",
        "\treturn val",
        "}",
        "",
    ])

    target = out_dir / "vault.go"
    target.write_text("\n".join(lines), encoding="utf-8")
    print(f"Generated {target} ({len(names)} encrypted entries)")


if __name__ == "__main__":
    main()
