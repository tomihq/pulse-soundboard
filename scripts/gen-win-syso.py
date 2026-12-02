#!/usr/bin/env python3
"""Generate an amd64 COFF .syso resource file containing icon, version info, and manifest."""
import struct
import sys


def pad4(b: bytes) -> bytes:
    rem = len(b) % 4
    return b + (b"\x00" * (4 - rem) if rem else b"")


def u16z(s: str) -> bytes:
    return (s + "\x00").encode("utf-16le")


def ver_block(key: str, val: bytes, val_type: int, children: bytes = b"") -> bytes:
    # VS_VERSIONINFO / StringFileInfo / StringTable / String / VarFileInfo
    key_b = u16z(key)
    hdr_len = 6 + len(key_b)
    hdr_pad = (4 - (hdr_len % 4)) % 4
    val_len_field = len(val) // 2 if val_type == 1 else len(val)
    body = key_b + (b"\x00" * hdr_pad) + val
    if val:
        body = pad4(body)
    body += children
    total_len = 6 + len(body)
    return struct.pack("<HHH", total_len, val_len_field, val_type) + body


def build_version_info() -> bytes:
    # VS_FIXEDFILEINFO
    fixed = struct.pack(
        "<IIIIIIIIIIIII",
        0xFEEF04BD,  # dwSignature
        0x00010000,  # dwStrucVersion
        (0 << 16) | 2,  # dwFileVersionMS (0.2)
        0,           # dwFileVersionLS (.0.0)
        (0 << 16) | 2,  # dwProductVersionMS
        0,           # dwProductVersionLS
        0x3F,        # dwFileFlagsMask
        0,           # dwFileFlags
        0x00040004,  # dwFileOS (VOS_NT_WINDOWS32)
        0x00000001,  # dwFileType (VFT_APP)
        0,           # dwFileSubtype
        0, 0,        # dwFileDateMS, LS
    )
    strings = [
        ("CompanyName", "tomihq"),
        ("FileDescription", "Live Engine Soundboard"),
        ("FileVersion", "0.2.0.0"),
        ("InternalName", "live-engine-soundboard-ui"),
        ("OriginalFilename", "Live Engine Soundboard.exe"),
        ("ProductName", "Live Engine Soundboard"),
        ("ProductVersion", "0.2.0.0"),
    ]
    st_children = b"".join(pad4(ver_block(k, u16z(v), 1)) for k, v in strings)
    st = pad4(ver_block("040904b0", b"", 1, st_children))
    sfi = pad4(ver_block("StringFileInfo", b"", 1, st))
    var = pad4(ver_block("Translation", struct.pack("<HH", 0x0409, 0x04B0), 0))
    vfi = pad4(ver_block("VarFileInfo", b"", 1, var))
    return ver_block("VS_VERSION_INFO", fixed, 0, sfi + vfi)


def build_manifest() -> bytes:
    return (
        '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n'
        '<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">\n'
        '  <assemblyIdentity version="0.2.0.0" processorArchitecture="amd64" '
        'name="tomihq.LiveEngineSoundboard" type="win32"/>\n'
        '  <description>Live Engine Soundboard</description>\n'
        '  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">\n'
        '    <security>\n'
        '      <requestedPrivileges>\n'
        '        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>\n'
        '      </requestedPrivileges>\n'
        '    </security>\n'
        '  </trustInfo>\n'
        '  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">\n'
        '    <application>\n'
        '      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>\n'
        '    </application>\n'
        '  </compatibility>\n'
        '  <application xmlns="urn:schemas-microsoft-com:asm.v3">\n'
        '    <windowsSettings>\n'
        '      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>\n'
        '    </windowsSettings>\n'
        '  </application>\n'
        '</assembly>\n'
    ).encode("utf-8")


def parse_ico(ico_path: str):
    raw = open(ico_path, "rb").read()
    reserved, typ, count = struct.unpack_from("<HHH", raw, 0)
    assert reserved == 0 and typ == 1
    icons = []
    grp_entries = []
    for i in range(count):
        w, h, cc, res, planes, bpp, size, offset = struct.unpack_from("<BBBBHHII", raw, 6 + i * 16)
        img_data = raw[offset : offset + size]
        icon_id = i + 1
        icons.append((icon_id, img_data))
        grp_entries.append(struct.pack("<BBBBHHIH", w, h, cc, res, planes, bpp, size, icon_id))
    grp_data = struct.pack("<HHH", 0, 1, count) + b"".join(grp_entries)
    return icons, grp_data


def build_rsrc(resources: dict) -> tuple[bytes, list[tuple[int, int]]]:
    # resources: {type_id: {res_id: bytes}}
    # 3-level tree: Type -> Name/ID -> Language (0x0409)
    types = sorted(resources.keys())
    # Calculate directory sizes:
    # Level 1 (root): 16 + 8*len(types)
    l1_size = 16 + 8 * len(types)
    l2_offsets = {}
    cursor = l1_size
    for t in types:
        l2_offsets[t] = cursor
        cursor += 16 + 8 * len(resources[t])
    l3_offsets = {}
    for t in types:
        for r_id in sorted(resources[t].keys()):
            l3_offsets[(t, r_id)] = cursor
            cursor += 16 + 8  # 1 language entry
    data_entries_offset = cursor
    num_leaves = sum(len(resources[t]) for t in types)
    payload_offset = data_entries_offset + 16 * num_leaves

    buf = bytearray()
    # Level 1
    buf += struct.pack("<IIHHHH", 0, 0, 0, 0, 0, len(types))
    for t in types:
        buf += struct.pack("<II", t, 0x80000000 | l2_offsets[t])
    # Level 2
    for t in types:
        ids = sorted(resources[t].keys())
        buf += struct.pack("<IIHHHH", 0, 0, 0, 0, 0, len(ids))
        for r_id in ids:
            buf += struct.pack("<II", r_id, 0x80000000 | l3_offsets[(t, r_id)])
    # Level 3
    leaf_idx = 0
    for t in types:
        for r_id in sorted(resources[t].keys()):
            buf += struct.pack("<IIHHHH", 0, 0, 0, 0, 0, 1)
            buf += struct.pack("<II", 0x0409, data_entries_offset + leaf_idx * 16)
            leaf_idx += 1

    # Data entries + payloads + relocations
    relocs = []
    payloads = bytearray()
    cur_data = payload_offset
    for t in types:
        for r_id in sorted(resources[t].keys()):
            data = resources[t][r_id]
            rva_field_offset = len(buf)
            relocs.append((rva_field_offset, 3))  # IMAGE_REL_AMD64_ADDR32NB = 3
            buf += struct.pack("<IIII", cur_data, len(data), 0, 0)
            padded = pad4(data)
            payloads += padded
            cur_data += len(padded)

    return bytes(buf + payloads), relocs


def write_syso(ico_path: str, out_path: str):
    icons, grp_data = parse_ico(ico_path)
    resources = {
        3: {icon_id: data for icon_id, data in icons},  # RT_ICON
        14: {1: grp_data},                              # RT_GROUP_ICON
        16: {1: build_version_info()},                  # RT_VERSION
        24: {1: build_manifest()},                      # RT_MANIFEST
    }
    rsrc_bytes, relocs = build_rsrc(resources)

    # COFF Header (20 bytes) + 1 Section Header (40 bytes) = 60 bytes
    sec_raw_ptr = 60
    reloc_ptr = sec_raw_ptr + len(rsrc_bytes)
    coff_hdr = struct.pack(
        "<HHIIIHH",
        0x8664,      # IMAGE_FILE_MACHINE_AMD64
        1,           # NumberOfSections
        0,           # TimeDateStamp
        0,           # PointerToSymbolTable
        0,           # NumberOfSymbols
        0,           # SizeOfOptionalHeader
        0x0004,      # IMAGE_FILE_LINE_NUMS_STRIPPED
    )
    # Minimal 1-symbol table so relocations reference symbol index 0 (.rsrc section)
    sym_table_ptr = reloc_ptr + len(relocs) * 10
    coff_hdr = struct.pack(
        "<HHIIIHH",
        0x8664, 1, 0, sym_table_ptr, 1, 0, 0x0004
    )
    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,
        0,
        len(rsrc_bytes),
        sec_raw_ptr,
        reloc_ptr,
        0,
        len(relocs),
        0,
        0x40000040,  # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    reloc_bytes = b"".join(struct.pack("<IIH", off, 0, typ) for off, typ in relocs)
    sym_bytes = struct.pack("<8sIHHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0) + struct.pack("<I", 4)  # string table size=4

    with open(out_path, "wb") as f:
        f.write(coff_hdr + sec_hdr + rsrc_bytes + reloc_bytes + sym_bytes)


if __name__ == "__main__":
    write_syso(sys.argv[1], sys.argv[2])
