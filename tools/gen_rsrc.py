"""
Generates:
  1. cmd/agy-unlocker/rsrc_windows_amd64.syso (COFF AMD64 .rsrc object) embedding:
     - RT_ICON (3) + RT_GROUP_ICON (14): 256x256 PNG + 64/48/32/16 32-bit BGRA DIB icons
     - RT_MANIFEST (24, ID 1): Common-Controls v6 visual styles + PerMonitorV2 High-DPI
  2. internal/config/logo_data.go: deterministic embedded 256x256 RGBA PNG of assets/logo.png
     shared by the Windows GDI header logo and Linux --install-desktop icon.

Zero external Python packages required (Python 3 stdlib only).
"""
import pathlib
import struct
import zlib

MANIFEST_XML = b"""<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="amd64" name="Agy.DesktopLauncher" type="win32"/>
  <description>Antigravity Desktop Launcher</description>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="amd64" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <asmv3:application>
    <asmv3:windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2,PerMonitor</dpiAwareness>
    </asmv3:windowsSettings>
  </asmv3:application>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
</assembly>
"""


def _paeth(a: int, b: int, c: int) -> int:
    p = a + b - c
    pa = abs(p - a)
    pb = abs(p - b)
    pc = abs(p - c)
    if pa <= pb and pa <= pc:
        return a
    if pb <= pc:
        return b
    return c


def decode_png_rgba(png_bytes: bytes) -> tuple[int, int, bytearray]:
    """Decode an 8-bit RGB or RGBA non-interlaced PNG into raw RGBA bytes."""
    if png_bytes[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("invalid PNG signature")

    pos = 8
    width = height = bit_depth = color_type = interlace = 0
    idat_parts = []
    while pos < len(png_bytes):
        length, tag = struct.unpack(">I4s", png_bytes[pos : pos + 8])
        payload = png_bytes[pos + 8 : pos + 8 + length]
        pos += 12 + length
        if tag == b"IHDR":
            width, height, bit_depth, color_type, comp, filt, interlace = struct.unpack(">IIBBBBB", payload)
            if bit_depth != 8 or color_type not in (2, 6) or comp != 0 or filt != 0 or interlace != 0:
                raise ValueError(f"unsupported PNG format: depth={bit_depth} color={color_type} interlace={interlace}")
        elif tag == b"IDAT":
            idat_parts.append(payload)
        elif tag == b"IEND":
            break

    raw = zlib.decompress(b"".join(idat_parts))
    bpp = 4 if color_type == 6 else 3
    stride = width * bpp
    recon = bytearray(height * stride)

    src = 0
    for y in range(height):
        ftype = raw[src]
        src += 1
        row_off = y * stride
        prev_off = (y - 1) * stride
        for x in range(stride):
            val = raw[src]
            src += 1
            a = recon[row_off + x - bpp] if x >= bpp else 0
            b = recon[prev_off + x] if y > 0 else 0
            c = recon[prev_off + x - bpp] if (y > 0 and x >= bpp) else 0
            if ftype == 0:
                recon[row_off + x] = val
            elif ftype == 1:
                recon[row_off + x] = (val + a) & 0xFF
            elif ftype == 2:
                recon[row_off + x] = (val + b) & 0xFF
            elif ftype == 3:
                recon[row_off + x] = (val + ((a + b) >> 1)) & 0xFF
            elif ftype == 4:
                recon[row_off + x] = (val + _paeth(a, b, c)) & 0xFF
            else:
                raise ValueError(f"unsupported PNG filter type {ftype}")

    if bpp == 4:
        return width, height, recon

    rgba = bytearray(width * height * 4)
    for i in range(width * height):
        rgba[i * 4 : i * 4 + 3] = recon[i * 3 : i * 3 + 3]
        rgba[i * 4 + 3] = 255
    return width, height, rgba


def resize_rgba_premultiplied(
    src_w: int, src_h: int, src_rgba: bytearray, dst_w: int, dst_h: int
) -> bytearray:
    """High-quality premultiplied-alpha area-averaging downsampler (or bilinear upsampler)."""
    if src_w == dst_w and src_h == dst_h:
        return bytearray(src_rgba)

    # Pre-build premultiplied float buffers for fast inner loops.
    total_src = src_w * src_h
    pr = [0.0] * total_src
    pg = [0.0] * total_src
    pb = [0.0] * total_src
    pa = [0.0] * total_src
    for idx in range(total_src):
        o = idx * 4
        a = src_rgba[o + 3] / 255.0
        pa[idx] = a
        if a > 0.0:
            pr[idx] = src_rgba[o] * a
            pg[idx] = src_rgba[o + 1] * a
            pb[idx] = src_rgba[o + 2] * a

    out = bytearray(dst_w * dst_h * 4)
    sx_scale = src_w / float(dst_w)
    sy_scale = src_h / float(dst_h)

    for dy in range(dst_h):
        sy0 = dy * sy_scale
        sy1 = (dy + 1) * sy_scale
        iy0 = max(0, int(sy0))
        iy1 = min(src_h - 1, int(sy1 - 1e-9) if sy1 > sy0 else iy0)
        y_weights = []
        for sy in range(iy0, iy1 + 1):
            wy = min(sy1, sy + 1.0) - max(sy0, float(sy))
            if wy > 0.0:
                y_weights.append((sy * src_w, wy))

        for dx in range(dst_w):
            sx0 = dx * sx_scale
            sx1 = (dx + 1) * sx_scale
            ix0 = max(0, int(sx0))
            ix1 = min(src_w - 1, int(sx1 - 1e-9) if sx1 > sx0 else ix0)

            acc_r = acc_g = acc_b = acc_a = acc_w = 0.0
            for sy_off, wy in y_weights:
                for sx in range(ix0, ix1 + 1):
                    wx = min(sx1, sx + 1.0) - max(sx0, float(sx))
                    w = wx * wy
                    if w <= 0.0:
                        continue
                    sidx = sy_off + sx
                    acc_r += pr[sidx] * w
                    acc_g += pg[sidx] * w
                    acc_b += pb[sidx] * w
                    acc_a += pa[sidx] * w
                    acc_w += w

            d_off = (dy * dst_w + dx) * 4
            if acc_w > 0.0 and acc_a > 1e-6:
                out_a = acc_a / acc_w
                r = int(round(acc_r / acc_a))
                g = int(round(acc_g / acc_a))
                b = int(round(acc_b / acc_a))
                a_byte = int(round(out_a * 255.0))
                out[d_off] = max(0, min(255, r))
                out[d_off + 1] = max(0, min(255, g))
                out[d_off + 2] = max(0, min(255, b))
                out[d_off + 3] = max(0, min(255, a_byte))

    return out


def encode_png_rgba(w: int, h: int, rgba: bytearray) -> bytes:
    """Encode raw RGBA bytes as an 8-bit RGBA PNG using Sub filtering."""
    stride = w * 4
    rows = []
    for y in range(h):
        row = bytearray(1 + stride)
        row[0] = 1  # PNG Sub filter for significantly smaller size
        base = y * stride
        for x in range(stride):
            left = rgba[base + x - 4] if x >= 4 else 0
            row[1 + x] = (rgba[base + x] - left) & 0xFF
        rows.append(bytes(row))
    raw_data = b"".join(rows)

    def chunk(tag: bytes, payload: bytes) -> bytes:
        crc = zlib.crc32(tag + payload) & 0xFFFFFFFF
        return struct.pack(">I", len(payload)) + tag + payload + struct.pack(">I", crc)

    ihdr = struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)
    idat = zlib.compress(raw_data, 9)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", idat) + chunk(b"IEND", b"")


def encode_win32_dib_icon(w: int, h: int, rgba: bytearray) -> bytes:
    """Encode 32-bit BGRA BITMAPINFOHEADER + bottom-up XOR mask + 1bpp AND mask."""
    xor_sz = w * h * 4
    and_stride = ((w + 31) // 32) * 4
    and_sz = and_stride * h

    bih = struct.pack(
        "<IIIHHIIIIII",
        40,              # biSize
        w,               # biWidth
        h * 2,           # biHeight (XOR + AND)
        1,               # biPlanes
        32,              # biBitCount
        0,               # biCompression = BI_RGB
        xor_sz + and_sz, # biSizeImage
        0, 0, 0, 0,
    )

    xor_buf = bytearray(xor_sz)
    and_buf = bytearray(and_sz)
    for y in range(h):
        src_y = h - 1 - y  # bottom-up
        for x in range(w):
            so = (src_y * w + x) * 4
            do = (y * w + x) * 4
            r, g, b, a = rgba[so], rgba[so + 1], rgba[so + 2], rgba[so + 3]
            xor_buf[do] = b
            xor_buf[do + 1] = g
            xor_buf[do + 2] = r
            xor_buf[do + 3] = a
            if a == 0:
                and_buf[y * and_stride + (x >> 3)] |= 0x80 >> (x & 7)

    return bih + bytes(xor_buf) + bytes(and_buf)


def align4(b: bytes) -> bytes:
    rem = len(b) % 4
    return b if rem == 0 else b + b"\x00" * (4 - rem)


def load_logo_frames(logo_path: pathlib.Path) -> dict[int, tuple[bytearray, bytes]]:
    src_w, src_h, src_rgba = decode_png_rgba(logo_path.read_bytes())
    frames = {}
    for sz in (256, 64, 48, 32, 16):
        rgba = resize_rgba_premultiplied(src_w, src_h, src_rgba, sz, sz)
        png = encode_png_rgba(sz, sz, rgba)
        frames[sz] = (rgba, png)
    return frames


def build_rsrc_coff(frames: dict[int, tuple[bytearray, bytes]]) -> bytes:
    # Embed 256x256 as PNG (Vista+ standard) and 64/48/32/16 as uncompressed 32-bit BGRA DIBs
    # so Explorer, Taskbar, Titlebar, and System Tray pick exact native frames with zero scaling loss.
    icon_specs = [
        (256, frames[256][1]),
        (64, encode_win32_dib_icon(64, 64, frames[64][0])),
        (48, encode_win32_dib_icon(48, 48, frames[48][0])),
        (32, encode_win32_dib_icon(32, 32, frames[32][0])),
        (16, encode_win32_dib_icon(16, 16, frames[16][0])),
    ]

    grp_icon = struct.pack("<HHH", 0, 1, len(icon_specs))
    for idx, (sz, blob) in enumerate(icon_specs, start=1):
        dim = 0 if sz >= 256 else sz
        grp_icon += struct.pack("<BBBBHHIH", dim, dim, 0, 0, 1, 32, len(blob), idx)

    # Resource tree structure (Type IDs ascending: 3=RT_ICON, 14=RT_GROUP_ICON, 24=RT_MANIFEST):
    #   Root: 3 entries (Type 3, Type 14, Type 24)
    #   Type 3: len(icon_specs) entries (ID 1..N)
    #   Type 14: 1 entry (ID 1)
    #   Type 24: 1 entry (ID 1)
    #   Language dirs: N + 2 entries (each 1 entry -> Lang 0x0409)
    #   Data entries: N + 2 IMAGE_RESOURCE_DATA_ENTRY structs (16 bytes each)
    def dir_hdr(num_id: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, num_id)

    def dir_ent(id_val: int, offset: int, is_dir: bool) -> bytes:
        off = (offset | 0x80000000) if is_dir else offset
        return struct.pack("<II", id_val, off)

    n_icons = len(icon_specs)
    n_leaves = n_icons + 2

    off_root = 0
    sz_root = 16 + 3 * 8
    off_t3 = off_root + sz_root
    sz_t3 = 16 + n_icons * 8
    off_t14 = off_t3 + sz_t3
    sz_t14 = 16 + 1 * 8
    off_t24 = off_t14 + sz_t14
    sz_t24 = 16 + 1 * 8

    off_lang_start = off_t24 + sz_t24
    sz_lang = 16 + 1 * 8  # 24 bytes each
    off_data_entries = off_lang_start + n_leaves * sz_lang
    off_payloads = off_data_entries + n_leaves * 16

    payloads = [blob for _, blob in icon_specs] + [grp_icon, MANIFEST_XML]
    payload_offsets = []
    blob_bytes = bytearray()
    cur = off_payloads
    for p in payloads:
        payload_offsets.append((cur, len(p)))
        padded = align4(p)
        blob_bytes.extend(padded)
        cur += len(padded)

    tree = bytearray()
    # Level 1: Root
    tree.extend(dir_hdr(3))
    tree.extend(dir_ent(3, off_t3, True))
    tree.extend(dir_ent(14, off_t14, True))
    tree.extend(dir_ent(24, off_t24, True))
    # Level 2: Type 3 (RT_ICON)
    tree.extend(dir_hdr(n_icons))
    for idx in range(n_icons):
        tree.extend(dir_ent(idx + 1, off_lang_start + idx * sz_lang, True))
    # Level 2: Type 14 (RT_GROUP_ICON)
    tree.extend(dir_hdr(1))
    tree.extend(dir_ent(1, off_lang_start + n_icons * sz_lang, True))
    # Level 2: Type 24 (RT_MANIFEST)
    tree.extend(dir_hdr(1))
    tree.extend(dir_ent(1, off_lang_start + (n_icons + 1) * sz_lang, True))
    # Level 3: Lang dirs (0x0409 = en-US)
    for idx in range(n_leaves):
        tree.extend(dir_hdr(1))
        tree.extend(dir_ent(0x0409, off_data_entries + idx * 16, False))

    assert len(tree) == off_data_entries

    reloc_addrs = []
    data_ent_bytes = bytearray()
    for idx, (poff, plen) in enumerate(payload_offsets):
        reloc_addrs.append(off_data_entries + idx * 16)
        data_ent_bytes.extend(struct.pack("<IIII", poff, plen, 0, 0))

    rsrc_data = bytes(tree) + bytes(data_ent_bytes) + bytes(blob_bytes)

    coff_hdr_sz = 20
    sec_hdr_sz = 40
    raw_ptr = coff_hdr_sz + sec_hdr_sz
    reloc_ptr = raw_ptr + len(rsrc_data)
    num_relocs = len(reloc_addrs)
    sym_ptr = reloc_ptr + num_relocs * 10

    coff_hdr = struct.pack(
        "<HHIIIHH",
        0x8664,
        1,
        0,
        sym_ptr,
        1,
        0,
        0,
    )

    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,
        0,
        len(rsrc_data),
        raw_ptr,
        reloc_ptr,
        0,
        num_relocs,
        0,
        0x40000040,
    )

    relocs = b"".join(struct.pack("<IIH", addr, 0, 0x0003) for addr in reloc_addrs)
    sym0 = struct.pack("<8sIhHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)
    str_tab = struct.pack("<I", 4)

    return coff_hdr + sec_hdr + rsrc_data + relocs + sym0 + str_tab


def build_macos_icns(logo_path: pathlib.Path) -> bytes:
    """Build a Retina-ready Apple ICNS icon with ic08 (256x256) and ic09 (512x512) PNG chunks."""
    src_w, src_h, src_rgba = decode_png_rgba(logo_path.read_bytes())
    chunks = []
    for tag, sz in ((b"ic08", 256), (b"ic09", 512)):
        rgba = resize_rgba_premultiplied(src_w, src_h, src_rgba, sz, sz)
        png = encode_png_rgba(sz, sz, rgba)
        chunks.append(tag + struct.pack(">I", 8 + len(png)) + png)
    body = b"".join(chunks)
    return b"icns" + struct.pack(">I", 8 + len(body)) + body


def write_logo_go(dst: pathlib.Path, png_bytes: bytes) -> None:
    lines = [
        "// Code generated by tools/gen_rsrc.py from assets/logo.png; DO NOT EDIT.",
        "",
        "package config",
        "",
        "// LogoPNG returns the embedded 256x256 RGBA PNG brand logo.",
        "func LogoPNG() []byte {",
        "\tout := make([]byte, len(logoPNGBytes))",
        "\tcopy(out, logoPNGBytes)",
        "\treturn out",
        "}",
        "",
        "var logoPNGBytes = []byte{",
    ]
    for i in range(0, len(png_bytes), 16):
        chunk = ", ".join(f"0x{b:02x}" for b in png_bytes[i : i + 16])
        lines.append(f"\t{chunk},")
    lines.append("}")
    lines.append("")
    dst.write_bytes("\n".join(lines).encode("utf-8"))


if __name__ == "__main__":
    root = pathlib.Path(__file__).resolve().parent.parent
    logo_src = root / "assets" / "logo.png"
    frames = load_logo_frames(logo_src)

    cmd_dir = root / "cmd" / "agy-unlocker"
    cmd_dir.mkdir(parents=True, exist_ok=True)
    syso_target = cmd_dir / "rsrc_windows_amd64.syso"
    syso_data = build_rsrc_coff(frames)
    syso_target.write_bytes(syso_data)
    print(f"Generated {syso_target} ({len(syso_data)} bytes)")

    logo_go_target = root / "internal" / "config" / "logo_data.go"
    write_logo_go(logo_go_target, frames[256][1])
    print(f"Generated {logo_go_target} ({len(frames[256][1])} bytes PNG)")
