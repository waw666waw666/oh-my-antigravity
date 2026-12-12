"""
Generates rsrc_windows_amd64.syso (COFF AMD64 .rsrc object) embedding:
  1. RT_ICON (3) + RT_GROUP_ICON (14): crisp 64x64 & 32x32 32-bit RGBA app icon
  2. RT_MANIFEST (24, ID 1): Common-Controls v6 visual styles + PerMonitorV2 High-DPI
Zero external tools (no windres/rc.exe required).
"""
import math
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


def make_png_icon(size: int) -> bytes:
    """Render a clean anti-aliased rounded-square blue/cyan shield-'A' icon as PNG bytes."""
    rows = []
    cx = (size - 1) / 2.0
    cy = (size - 1) / 2.0
    rad = size * 0.44
    corner = size * 0.22

    for y in range(size):
        row = bytearray([0])  # filter type 0
        for x in range(size):
            # Rounded rectangle signed distance
            dx = max(abs(x - cx) - (rad - corner), 0.0)
            dy = max(abs(y - cy) - (rad - corner), 0.0)
            dist = math.hypot(dx, dy) - corner
            alpha_bg = max(0.0, min(1.0, 0.5 - dist))
            if alpha_bg <= 0.0:
                row.extend((0, 0, 0, 0))
                continue

            # Rich gradient background: deep royal blue -> vibrant cyan-blue
            t = (x + y) / (2.0 * size)
            r = int(20 + 28 * t)
            g = int(88 + 115 * t)
            b = int(210 + 42 * t)

            # Draw crisp white 'A' / rocket chevron glyph in center
            nx = (x - cx) / (size * 0.28)
            ny = (y - cy) / (size * 0.28)
            # Two legs of 'A' meeting at top (0, -0.82) down to (+-0.72, +0.78)
            leg_l = abs((nx + 0.36 * (ny - 0.0)) - (-0.36 * 0.82 + 0.0))
            # Exact distance to left segment (-0.68, 0.78) -> (0.0, -0.82)
            def seg_dist(px, py, x1, y1, x2, y2):
                vx, vy = x2 - x1, y2 - y1
                wx, wy = px - x1, py - y1
                c1 = vx * wx + vy * wy
                c2 = vx * vx + vy * vy
                u = max(0.0, min(1.0, c1 / c2))
                return math.hypot(px - (x1 + u * vx), py - (y1 + u * vy))

            d1 = seg_dist(nx, ny, -0.66, 0.76, 0.0, -0.80)
            d2 = seg_dist(nx, ny, 0.66, 0.76, 0.0, -0.80)
            d3 = seg_dist(nx, ny, -0.36, 0.22, 0.36, 0.22)
            glyph_d = min(d1, d2, d3)
            stroke = 0.145
            glyph_cov = max(0.0, min(1.0, (stroke - glyph_d) * (size * 0.28)))

            if glyph_cov > 0.0:
                r = int(r * (1.0 - glyph_cov) + 255 * glyph_cov)
                g = int(g * (1.0 - glyph_cov) + 255 * glyph_cov)
                b = int(b * (1.0 - glyph_cov) + 255 * glyph_cov)

            row.extend((r, g, b, int(alpha_bg * 255)))
        rows.append(bytes(row))

    raw_data = b"".join(rows)

    def chunk(tag: bytes, payload: bytes) -> bytes:
        crc = zlib.crc32(tag + payload) & 0xFFFFFFFF
        return struct.pack(">I", len(payload)) + tag + payload + struct.pack(">I", crc)

    ihdr = struct.pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0)
    idat = zlib.compress(raw_data, 9)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", idat) + chunk(b"IEND", b"")


def align4(b: bytes) -> bytes:
    rem = len(b) % 4
    return b if rem == 0 else b + b"\x00" * (4 - rem)


def build_rsrc_coff() -> bytes:
    icon64 = make_png_icon(64)
    icon32 = make_png_icon(32)

    # GRPICONDIR + 2x GRPICONDIRENTRY (14 bytes each; nID = 1 and 2)
    grp_icon = struct.pack("<HHH", 0, 1, 2)
    grp_icon += struct.pack("<BBBBHHIH", 64, 64, 0, 0, 1, 32, len(icon64), 1)
    grp_icon += struct.pack("<BBBBHHIH", 32, 32, 0, 0, 1, 32, len(icon32), 2)

    # Resource tree structure (sorted by Type ID ascending: 3=RT_ICON, 14=RT_GROUP_ICON, 24=RT_MANIFEST):
    # Level 1 (Root): 3 entries -> Type 3, Type 14, Type 24
    # Level 2 (Name/ID dirs):
    #   Type 3  -> 2 entries (ID 1, ID 2)
    #   Type 14 -> 1 entry   (ID 1)
    #   Type 24 -> 1 entry   (ID 1)
    # Level 3 (Language dirs, 4 total, each 1 entry -> Lang 0x0409):
    #   (3,1)->Data0, (3,2)->Data1, (14,1)->Data2, (24,1)->Data3
    # Data Entries: 4x IMAGE_RESOURCE_DATA_ENTRY (16 bytes each)

    def dir_hdr(num_id: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, num_id)

    def dir_ent(id_val: int, offset: int, is_dir: bool) -> bytes:
        off = (offset | 0x80000000) if is_dir else offset
        return struct.pack("<II", id_val, off)

    # Compute exact offsets inside .rsrc
    off_root = 0
    sz_root = 16 + 3 * 8  # 40

    off_t3 = off_root + sz_root        # 40
    sz_t3 = 16 + 2 * 8                 # 32
    off_t14 = off_t3 + sz_t3           # 72
    sz_t14 = 16 + 1 * 8                # 24
    off_t24 = off_t14 + sz_t14         # 96
    sz_t24 = 16 + 1 * 8                # 24

    off_l_3_1 = off_t24 + sz_t24       # 120 (sz 24)
    off_l_3_2 = off_l_3_1 + 24         # 144 (sz 24)
    off_l_14_1 = off_l_3_2 + 24        # 168 (sz 24)
    off_l_24_1 = off_l_14_1 + 24       # 192 (sz 24)

    off_data_entries = off_l_24_1 + 24  # 216
    # 4 data entries * 16 = 64 bytes -> raw payloads start at 280
    off_payloads = off_data_entries + 4 * 16  # 280

    payloads = [icon64, icon32, grp_icon, MANIFEST_XML]
    payload_offsets = []
    blob = bytearray()
    cur = off_payloads
    for p in payloads:
        payload_offsets.append((cur, len(p)))
        padded = align4(p)
        blob.extend(padded)
        cur += len(padded)

    tree = bytearray()
    # Root
    tree.extend(dir_hdr(3))
    tree.extend(dir_ent(3, off_t3, True))
    tree.extend(dir_ent(14, off_t14, True))
    tree.extend(dir_ent(24, off_t24, True))
    # Type 3 (RT_ICON)
    tree.extend(dir_hdr(2))
    tree.extend(dir_ent(1, off_l_3_1, True))
    tree.extend(dir_ent(2, off_l_3_2, True))
    # Type 14 (RT_GROUP_ICON)
    tree.extend(dir_hdr(1))
    tree.extend(dir_ent(1, off_l_14_1, True))
    # Type 24 (RT_MANIFEST)
    tree.extend(dir_hdr(1))
    tree.extend(dir_ent(1, off_l_24_1, True))
    # Lang dirs (0x0409 = en-US)
    for idx in range(4):
        tree.extend(dir_hdr(1))
        tree.extend(dir_ent(0x0409, off_data_entries + idx * 16, False))

    assert len(tree) == off_data_entries

    reloc_addrs = []
    data_ent_bytes = bytearray()
    for idx, (poff, plen) in enumerate(payload_offsets):
        reloc_addrs.append(off_data_entries + idx * 16)  # OffsetToData field
        data_ent_bytes.extend(struct.pack("<IIII", poff, plen, 0, 0))

    rsrc_data = bytes(tree) + bytes(data_ent_bytes) + bytes(blob)

    # Build COFF Object (IMAGE_FILE_MACHINE_AMD64 = 0x8664)
    # Header (20B) + 1 Section Header (40B) + rsrc_data + 4 Relocs (10B each) + 1 Symbol (18B) + StringTable (4B)
    coff_hdr_sz = 20
    sec_hdr_sz = 40
    raw_ptr = coff_hdr_sz + sec_hdr_sz
    reloc_ptr = raw_ptr + len(rsrc_data)
    num_relocs = len(reloc_addrs)
    sym_ptr = reloc_ptr + num_relocs * 10

    coff_hdr = struct.pack(
        "<HHIIIHH",
        0x8664,      # Machine: AMD64
        1,           # NumberOfSections
        0,           # TimeDateStamp
        sym_ptr,     # PointerToSymbolTable
        1,           # NumberOfSymbols
        0,           # SizeOfOptionalHeader
        0,           # Characteristics
    )

    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,                  # VirtualSize
        0,                  # VirtualAddress
        len(rsrc_data),     # SizeOfRawData
        raw_ptr,            # PointerToRawData
        reloc_ptr,          # PointerToRelocations
        0,                  # PointerToLinenumbers
        num_relocs,         # NumberOfRelocations
        0,                  # NumberOfLinenumbers
        0x40000040,         # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )

    # IMAGE_REL_AMD64_ADDR32NB = 0x0003 against symbol 0 (.rsrc)
    relocs = b"".join(struct.pack("<IIH", addr, 0, 0x0003) for addr in reloc_addrs)

    # Symbol 0: ".rsrc", SectionNumber=1, Type=0, StorageClass=3 (IMAGE_SYM_CLASS_STATIC)
    sym0 = struct.pack("<8sIhHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)
    str_tab = struct.pack("<I", 4)  # empty string table (size=4)

    return coff_hdr + sec_hdr + rsrc_data + relocs + sym0 + str_tab


if __name__ == "__main__":
    root = pathlib.Path(__file__).resolve().parent.parent
    out_dir = root / "cmd" / "agy-unlocker"
    out_dir.mkdir(parents=True, exist_ok=True)
    target = out_dir / "rsrc_windows_amd64.syso"
    data = build_rsrc_coff()
    target.write_bytes(data)
    print(f"Generated {target} ({len(data)} bytes)")
