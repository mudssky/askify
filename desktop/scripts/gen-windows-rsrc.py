#!/usr/bin/env python3
"""
Generate Windows PE resource object (desktop/rsrc_windows_amd64.syso) containing:
  - RT_ICON (type 3, IDs 1..N): multi-size Windows icon images (16..256px)
  - RT_GROUP_ICON (type 14, ID 1 & ID 3): Explorer/Taskbar default (ID 1) + Wails v3 window icon (ID 3)
  - RT_MANIFEST (type 24, ID 1): side-by-side / MSIX Sparse Package identity manifest

Also generates spec-sized PNG logos for Sparse Package AppxManifest.xml (44x44, 50x50, 150x150).
Pure Python + ImageMagick (`magick`), zero windres/CGO required.
"""

from pathlib import Path
import struct
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parent.parent
APPICON_PNG = ROOT / "assets" / "appicon.png"
MANIFEST_XML = ROOT / "build" / "windows" / "askify-desktop.exe.manifest"
OUT_SYSO = ROOT / "rsrc_windows_amd64.syso"

RT_ICON = 3
RT_GROUP_ICON = 14
RT_MANIFEST = 24
LANG_EN_US = 1033


def generate_ico_and_logos() -> tuple[list[dict], bytes]:
    with tempfile.TemporaryDirectory() as tmp:
        ico_path = Path(tmp) / "appicon.ico"
        subprocess.run(
            [
                "magick",
                str(APPICON_PNG),
                "-define",
                "icon:auto-resize=256,64,48,32,24,16",
                str(ico_path),
            ],
            check=True,
        )
        ico_bytes = ico_path.read_bytes()

    # Also generate spec-sized Sparse Package PNG logos (24, 32, 44, 48, 50, 150)
    for size in (24, 32, 44, 48, 50, 150):
        out_png = ROOT / "assets" / f"win-logo-{size}.png"
        subprocess.run(
            [
                "magick",
                str(APPICON_PNG),
                "-resize",
                f"{size}x{size}",
                "-strip",
                f"PNG32:{out_png}",
            ],
            check=True,
        )

    reserved, img_type, count = struct.unpack_from("<HHH", ico_bytes, 0)
    if reserved != 0 or img_type != 1 or count == 0:
        raise ValueError(f"invalid ICO header: reserved={reserved} type={img_type} count={count}")

    entries = []
    grp_buf = bytearray(struct.pack("<HHH", 0, 1, count))
    for idx in range(count):
        off = 6 + idx * 16
        width, height, color_count, res, planes, bit_count, bytes_in_res, img_offset = struct.unpack_from(
            "<BBBBHHII", ico_bytes, off
        )
        icon_id = idx + 1
        img_data = ico_bytes[img_offset : img_offset + bytes_in_res]
        entries.append(
            {
                "id": icon_id,
                "data": img_data,
            }
        )
        # GRPICONDIRENTRY is 14 bytes (last field is uint16 nID instead of uint32 dwImageOffset)
        grp_buf.extend(
            struct.pack(
                "<BBBBHHIH",
                width,
                height,
                color_count,
                res,
                planes or 1,
                bit_count or 32,
                bytes_in_res,
                icon_id,
            )
        )

    return entries, bytes(grp_buf)


def build_rsrc_section(resources: list[tuple[int, int, int, bytes]]) -> tuple[bytes, list[int]]:
    """
    Build a Windows PE .rsrc section for integer (type_id, name_id, lang_id, data) tuples.
    Returns (section_bytes, data_rva_field_offsets) where each offset needs an IMAGE_REL_AMD64_ADDR32NB
    relocation pointing to the .rsrc section symbol.
    """
    # Group: type_id -> name_id -> lang_id -> data
    tree: dict[int, dict[int, dict[int, bytes]]] = {}
    for t_id, n_id, l_id, data in resources:
        tree.setdefault(t_id, {}).setdefault(n_id, {})[l_id] = data

    sorted_types = sorted(tree.keys())

    # Layout offsets inside .rsrc:
    # 1. Root dir table (16 + 8*len(sorted_types))
    # 2. Type-level dir tables (for each type: 16 + 8*len(names))
    # 3. Name-level dir tables (for each (type, name): 16 + 8*len(langs))
    # 4. IMAGE_RESOURCE_DATA_ENTRY list (16 bytes each)
    # 5. Raw resource payload bytes (4-byte aligned)
    pos = 0
    root_off = pos
    pos += 16 + 8 * len(sorted_types)

    type_dir_offs: dict[int, int] = {}
    for t_id in sorted_types:
        type_dir_offs[t_id] = pos
        pos += 16 + 8 * len(tree[t_id])

    name_dir_offs: dict[tuple[int, int], int] = {}
    for t_id in sorted_types:
        for n_id in sorted(tree[t_id].keys()):
            name_dir_offs[(t_id, n_id)] = pos
            pos += 16 + 8 * len(tree[t_id][n_id])

    data_entry_offs: dict[tuple[int, int, int], int] = {}
    for t_id in sorted_types:
        for n_id in sorted(tree[t_id].keys()):
            for l_id in sorted(tree[t_id][n_id].keys()):
                data_entry_offs[(t_id, n_id, l_id)] = pos
                pos += 16

    # Align payload region to 4 bytes
    if pos % 4 != 0:
        pos += 4 - (pos % 4)

    payload_offs: dict[tuple[int, int, int], int] = {}
    for t_id in sorted_types:
        for n_id in sorted(tree[t_id].keys()):
            for l_id in sorted(tree[t_id][n_id].keys()):
                payload_offs[(t_id, n_id, l_id)] = pos
                pos += len(tree[t_id][n_id][l_id])
                if pos % 4 != 0:
                    pos += 4 - (pos % 4)

    buf = bytearray(pos)
    reloc_offsets: list[int] = []

    def write_dir_header(offset: int, num_id_entries: int) -> None:
        struct.pack_into("<IIHHHH", buf, offset, 0, 0, 0, 0, 0, num_id_entries)

    # 1. Root directory
    write_dir_header(root_off, len(sorted_types))
    for idx, t_id in enumerate(sorted_types):
        struct.pack_into("<II", buf, root_off + 16 + idx * 8, t_id, 0x80000000 | type_dir_offs[t_id])

    # 2. Type directories
    for t_id in sorted_types:
        names = sorted(tree[t_id].keys())
        t_off = type_dir_offs[t_id]
        write_dir_header(t_off, len(names))
        for idx, n_id in enumerate(names):
            struct.pack_into("<II", buf, t_off + 16 + idx * 8, n_id, 0x80000000 | name_dir_offs[(t_id, n_id)])

    # 3. Name directories
    for t_id in sorted_types:
        for n_id in sorted(tree[t_id].keys()):
            langs = sorted(tree[t_id][n_id].keys())
            n_off = name_dir_offs[(t_id, n_id)]
            write_dir_header(n_off, len(langs))
            for idx, l_id in enumerate(langs):
                struct.pack_into("<II", buf, n_off + 16 + idx * 8, l_id, data_entry_offs[(t_id, n_id, l_id)])

    # 4. Data entries + 5. Payloads
    for t_id in sorted_types:
        for n_id in sorted(tree[t_id].keys()):
            for l_id in sorted(tree[t_id][n_id].keys()):
                data = tree[t_id][n_id][l_id]
                de_off = data_entry_offs[(t_id, n_id, l_id)]
                p_off = payload_offs[(t_id, n_id, l_id)]
                codepage = 65001 if t_id == RT_MANIFEST else 0
                struct.pack_into("<IIII", buf, de_off, p_off, len(data), codepage, 0)
                reloc_offsets.append(de_off)
                buf[p_off : p_off + len(data)] = data

    return bytes(buf), reloc_offsets


def build_coff_amd64(rsrc_bytes: bytes, reloc_offsets: list[int]) -> bytes:
    """Wrap .rsrc bytes + IMAGE_REL_AMD64_ADDR32NB relocations into an x86_64 COFF .syso file."""
    IMAGE_FILE_MACHINE_AMD64 = 0x8664
    IMAGE_SCN_CNT_INITIALIZED_DATA = 0x00000040
    IMAGE_SCN_MEM_READ = 0x40000000
    IMAGE_REL_AMD64_ADDR32NB = 0x0003

    header_size = 20
    sec_header_size = 40
    raw_data_ptr = header_size + sec_header_size
    reloc_ptr = raw_data_ptr + len(rsrc_bytes)
    num_relocs = len(reloc_offsets)
    sym_table_ptr = reloc_ptr + num_relocs * 10
    num_syms = 1

    coff = bytearray()
    # COFF File Header (20 bytes)
    coff.extend(
        struct.pack(
            "<HHIIIHH",
            IMAGE_FILE_MACHINE_AMD64,
            1,  # NumberOfSections
            0,  # TimeDateStamp (deterministic)
            sym_table_ptr,
            num_syms,
            0,  # SizeOfOptionalHeader
            0,  # Characteristics
        )
    )
    # Section Header for ".rsrc\0\0\0" (40 bytes)
    coff.extend(
        struct.pack(
            "<8sIIIIIIHHI",
            b".rsrc\x00\x00\x00",
            0,  # VirtualSize
            0,  # VirtualAddress
            len(rsrc_bytes),
            raw_data_ptr,
            reloc_ptr,
            0,  # PointerToLinenumbers
            num_relocs,
            0,  # NumberOfLinenumbers
            IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ,
        )
    )
    # Raw .rsrc data
    coff.extend(rsrc_bytes)
    # Relocations (10 bytes each: VirtualAddress, SymbolTableIndex, Type)
    for rel_off in reloc_offsets:
        coff.extend(struct.pack("<IIH", rel_off, 0, IMAGE_REL_AMD64_ADDR32NB))
    # Symbol Table (18 bytes: ".rsrc\0\0\0" section symbol)
    coff.extend(struct.pack("<8sIhHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0))
    # String Table (4 bytes length = 4, empty)
    coff.extend(struct.pack("<I", 4))
    return bytes(coff)


def main() -> None:
    manifest_bytes = MANIFEST_XML.read_bytes()
    icon_entries, grp_icon_bytes = generate_ico_and_logos()

    resources: list[tuple[int, int, int, bytes]] = []
    for entry in icon_entries:
        resources.append((RT_ICON, entry["id"], LANG_EN_US, entry["data"]))
    # Embed RT_GROUP_ICON at BOTH ID 1 (Windows Explorer/Taskbar) and ID 3 (Wails v3 window icon)
    resources.append((RT_GROUP_ICON, 1, LANG_EN_US, grp_icon_bytes))
    resources.append((RT_GROUP_ICON, 3, LANG_EN_US, grp_icon_bytes))
    resources.append((RT_MANIFEST, 1, LANG_EN_US, manifest_bytes))

    rsrc_bytes, reloc_offsets = build_rsrc_section(resources)
    syso_bytes = build_coff_amd64(rsrc_bytes, reloc_offsets)
    OUT_SYSO.write_bytes(syso_bytes)
    print(
        f"Generated {OUT_SYSO} ({len(syso_bytes)} bytes): "
        f"{len(icon_entries)} RT_ICON + RT_GROUP_ICON(1,3) + RT_MANIFEST(1)"
    )


if __name__ == "__main__":
    main()
