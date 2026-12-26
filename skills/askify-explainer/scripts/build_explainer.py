#!/usr/bin/env python3
"""Compile a lightweight *.src.html explainer into a self-contained single-file HTML.

Replaces:
  - <!-- @kit:css --> with assets/explainer-kit.css wrapped in <style>...</style>
  - <!-- @kit:js -->  with assets/explainer-kit.js wrapped in <script>...</script>
  - Optional local relative <link rel="stylesheet" href="..."> and
    <script src="..."></script> references (when --inline-local is enabled)
  - Optional source code references (data-code-src="rel/path.go:10-40" or
    <span class="ex-code-ref">rel/path.go:10-40</span> when --root is supplied),
    embedding deduplicated source hunks into a JSON bundle for the built-in
    slide-over code viewer drawer.

Exit codes:
  0: compiled successfully
  1: missing input, invalid relative/source reference, or I/O error
"""

from __future__ import annotations

import argparse
import html as html_lib
import json
import re
import sys
from pathlib import Path
from typing import Any

SKILL_DIR = Path(__file__).resolve().parent.parent
KIT_CSS_PATH = SKILL_DIR / "assets" / "explainer-kit.css"
KIT_JS_PATH = SKILL_DIR / "assets" / "explainer-kit.js"

MAX_HUNK_LINES = 220
DEFAULT_CONTEXT_LINES = 6

LINK_CSS_RE = re.compile(
    r'<link\s+[^>]*rel=["\']stylesheet["\'][^>]*href=["\']([^"\']+)["\'][^>]*/?>',
    re.IGNORECASE,
)
SCRIPT_SRC_RE = re.compile(
    r'<script\s+[^>]*src=["\']([^"\']+)["\'][^>]*>\s*</script>',
    re.IGNORECASE,
)
EXPLICIT_CODE_TAG_RE = re.compile(
    r'(<(?P<tag>[a-zA-Z][a-zA-Z0-9:-]*)\b(?P<attrs>[^>]*?)\bdata-code-src=(?P<q>["\'])(?P<spec>[^"\']+)(?P=q)(?P<tail>[^>]*)>)',
    re.IGNORECASE,
)
IMPLICIT_CODE_REF_RE = re.compile(
    r'(<span\b(?P<attrs>[^>]*\bclass=["\'][^"\']*\bex-code-ref\b[^"\']*["\'][^>]*)>)(?P<inner>[^<]+)(</span>)',
    re.IGNORECASE,
)
SPEC_RE = re.compile(
    r"^(?P<path>[^:\s]+?)(?::(?P<ranges>\d+(?:-\d+)?(?:,\d+(?:-\d+)?)*))?$"
)

EXT_LANG_MAP = {
    ".go": "go",
    ".ts": "typescript",
    ".tsx": "tsx",
    ".js": "javascript",
    ".jsx": "jsx",
    ".mjs": "javascript",
    ".py": "python",
    ".rs": "rust",
    ".sh": "bash",
    ".sql": "sql",
    ".yaml": "yaml",
    ".yml": "yaml",
    ".json": "json",
    ".toml": "toml",
    ".html": "html",
    ".css": "css",
    ".md": "markdown",
}


def is_remote_url(href: str) -> bool:
    """Return True when href is an external URL or data URI that should not be read from disk."""
    lowered = href.strip().lower()
    return lowered.startswith(("http://", "https://", "//", "data:"))


def resolve_local_asset(base_dir: Path, raw_href: str) -> Path:
    """Resolve a local relative asset safely within or relative to base_dir."""
    candidate = (base_dir / raw_href).resolve()
    if not candidate.is_file():
        raise FileNotFoundError(f"local asset not found: {raw_href} (resolved to {candidate})")
    return candidate


def parse_code_spec(raw_spec: str) -> tuple[str, list[tuple[int, int]]]:
    """Parse 'path/to/file.go:10-25,40' into (relative_path, [(start, end), ...])."""
    cleaned = html_lib.unescape(raw_spec).strip()
    match = SPEC_RE.match(cleaned)
    if not match:
        raise ValueError(f"invalid code source spec: {raw_spec!r}")
    rel_path = match.group("path")
    ranges_raw = match.group("ranges")
    ranges: list[tuple[int, int]] = []
    if ranges_raw:
        for token in ranges_raw.split(","):
            if "-" in token:
                start_s, end_s = token.split("-", 1)
                start, end = int(start_s), int(end_s)
            else:
                start = end = int(token)
            if start < 1 or end < start:
                raise ValueError(f"invalid line range {token!r} in {raw_spec!r}")
            ranges.append((start, end))
    return rel_path, ranges


def resolve_source_file(source_root: Path, rel_path: str) -> Path:
    """Resolve a source file strictly inside source_root (blocks path traversal and symlink escapes)."""
    raw_path = Path(rel_path)
    if raw_path.is_absolute():
        raise ValueError(f"absolute source path is forbidden: {rel_path!r}")
    root_resolved = source_root.resolve()
    candidate = (root_resolved / raw_path).resolve()
    if not candidate.is_relative_to(root_resolved):
        raise ValueError(f"source path escapes root directory: {rel_path!r}")
    if not candidate.is_file():
        raise FileNotFoundError(f"source file not found under {root_resolved}: {rel_path!r}")
    return candidate


def extract_source_entry(
    entry_id: str,
    source_root: Path,
    rel_path: str,
    ranges: list[tuple[int, int]],
    context_lines: int = DEFAULT_CONTEXT_LINES,
) -> dict[str, Any]:
    """Read target source file and slice requested line ranges with optional surrounding context."""
    target = resolve_source_file(source_root, rel_path)
    raw_bytes = target.read_bytes()
    if b"\x00" in raw_bytes[:4096]:
        raise ValueError(f"binary file cannot be embedded as source: {rel_path!r}")
    all_lines = raw_bytes.decode("utf-8", errors="replace").splitlines()
    total_lines = len(all_lines)

    if total_lines == 0:
        hunks: list[dict[str, Any]] = []
    elif not ranges:
        end_line = min(total_lines, MAX_HUNK_LINES)
        hunks = [
            {
                "startLine": 1,
                "endLine": end_line,
                "focusStart": 1,
                "focusEnd": end_line,
                "truncated": total_lines > MAX_HUNK_LINES,
                "lines": all_lines[:end_line],
            }
        ]
    else:
        hunks = []
        for req_start, req_end in ranges:
            focus_start = min(req_start, total_lines)
            focus_end = min(req_end, total_lines)
            ctx = max(0, context_lines)
            slice_start = max(1, focus_start - ctx)
            slice_end = min(total_lines, focus_end + ctx)
            truncated = False
            if slice_end - slice_start + 1 > MAX_HUNK_LINES:
                slice_end = slice_start + MAX_HUNK_LINES - 1
                truncated = True
            hunks.append(
                {
                    "startLine": slice_start,
                    "endLine": slice_end,
                    "focusStart": focus_start,
                    "focusEnd": min(focus_end, slice_end),
                    "truncated": truncated,
                    "lines": all_lines[slice_start - 1 : slice_end],
                }
            )

    normalized_rel = Path(rel_path).as_posix()
    range_suffix = ""
    if ranges:
        parts = [f"{s}-{e}" if e > s else str(s) for s, e in ranges]
        range_suffix = ":" + ",".join(parts)

    return {
        "id": entry_id,
        "path": normalized_rel,
        "label": normalized_rel + range_suffix,
        "language": EXT_LANG_MAP.get(target.suffix.lower(), "text"),
        "totalLines": total_lines,
        "hunks": hunks,
    }


def inject_source_bundle(
    html: str,
    source_root: Path,
    auto_discover_refs: bool = False,
    context_lines: int = DEFAULT_CONTEXT_LINES,
) -> str:
    """Resolve source refs in HTML, bind data-code-id attributes, and embed a JSON source bundle."""
    entries: list[dict[str, Any]] = []
    by_key: dict[tuple[str, tuple[tuple[int, int], ...]], dict[str, Any]] = {}

    def register_spec(raw_spec: str) -> dict[str, Any]:
        rel_path, ranges = parse_code_spec(raw_spec)
        key = (Path(rel_path).as_posix(), tuple(ranges))
        existing = by_key.get(key)
        if existing is not None:
            return existing
        entry_id = f"src-{len(entries)}"
        entry = extract_source_entry(
            entry_id=entry_id,
            source_root=source_root,
            rel_path=rel_path,
            ranges=ranges,
            context_lines=context_lines,
        )
        entries.append(entry)
        by_key[key] = entry
        return entry

    def append_binding_attrs(open_tag: str, entry: dict[str, Any]) -> str:
        if "data-code-id=" in open_tag:
            return open_tag
        safe_title = html_lib.escape(f"点击查看源码：{entry['label']}", quote=True)
        extra = (
            f' data-code-id="{entry["id"]}"'
            f' role="button" tabindex="0"'
            f' title="{safe_title}"'
        )
        return open_tag[:-1] + extra + ">"

    def replace_explicit(match: re.Match[str]) -> str:
        open_tag = match.group(1)
        spec = match.group("spec")
        entry = register_spec(spec)
        return append_binding_attrs(open_tag, entry)

    html = EXPLICIT_CODE_TAG_RE.sub(replace_explicit, html)

    if auto_discover_refs:
        def replace_implicit(match: re.Match[str]) -> str:
            open_tag = match.group(1)
            inner = match.group("inner")
            close_tag = match.group(3)
            if "data-code-id=" in open_tag or "data-code-src=" in open_tag:
                return match.group(0)
            candidate_text = html_lib.unescape(inner).strip()
            if not candidate_text or "/" not in candidate_text:
                return match.group(0)
            try:
                entry = register_spec(candidate_text)
            except (ValueError, FileNotFoundError):
                return match.group(0)
            return append_binding_attrs(open_tag, entry) + inner + close_tag

        html = IMPLICIT_CODE_REF_RE.sub(replace_implicit, html)

    if not entries:
        return html

    # 转义 `</` 防止源码中的 `</script>` 提前截断 JSON script 标签
    bundle_json = json.dumps(entries, ensure_ascii=False).replace("</", "<\\/")
    bundle_tag = f'<script type="application/json" id="ex-source-bundle">{bundle_json}</script>'
    if "<!-- @kit:js -->" in html:
        return html.replace("<!-- @kit:js -->", f"{bundle_tag}\n  <!-- @kit:js -->", 1)
    if "</body>" in html:
        return html.replace("</body>", f"{bundle_tag}\n</body>", 1)
    return html + "\n" + bundle_tag


def compile_html(
    src_path: Path,
    inline_local: bool = True,
    source_root: Path | None = None,
    context_lines: int = DEFAULT_CONTEXT_LINES,
) -> str:
    """Read src_path, bind optional source snippets, inject kit CSS/JS, and inline local assets."""
    if not src_path.is_file():
        raise FileNotFoundError(f"source HTML not found: {src_path}")
    if not KIT_CSS_PATH.is_file() or not KIT_JS_PATH.is_file():
        raise FileNotFoundError(f"explainer kit assets missing under {SKILL_DIR / 'assets'}")

    html = src_path.read_text(encoding="utf-8")
    effective_root = source_root if source_root is not None else src_path.parent
    html = inject_source_bundle(
        html,
        source_root=effective_root,
        auto_discover_refs=source_root is not None,
        context_lines=context_lines,
    )

    kit_css = KIT_CSS_PATH.read_text(encoding="utf-8")
    kit_js = KIT_JS_PATH.read_text(encoding="utf-8")

    if "<!-- @kit:css -->" in html:
        html = html.replace("<!-- @kit:css -->", f"<style>\n{kit_css}\n</style>", 1)
    elif "</head>" in html:
        html = html.replace("</head>", f"<style>\n{kit_css}\n</style>\n</head>", 1)

    if "<!-- @kit:js -->" in html:
        html = html.replace("<!-- @kit:js -->", f"<script>\n{kit_js}\n</script>", 1)
    elif "</body>" in html:
        html = html.replace("</body>", f"<script>\n{kit_js}\n</script>\n</body>", 1)

    if inline_local:
        base_dir = src_path.parent

        def replace_css(match: re.Match[str]) -> str:
            href = match.group(1)
            if is_remote_url(href):
                return match.group(0)
            asset_text = resolve_local_asset(base_dir, href).read_text(encoding="utf-8")
            return f'<style data-inlined="{href}">\n{asset_text}\n</style>'

        def replace_js(match: re.Match[str]) -> str:
            href = match.group(1)
            if is_remote_url(href):
                return match.group(0)
            asset_text = resolve_local_asset(base_dir, href).read_text(encoding="utf-8")
            return f'<script data-inlined="{href}">\n{asset_text}\n</script>'

        html = LINK_CSS_RE.sub(replace_css, html)
        html = SCRIPT_SRC_RE.sub(replace_js, html)

    return html


def build_arg_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Compile a concise *.src.html explainer into a zero-dependency single-file HTML."
    )
    parser.add_argument("source", type=Path, help="Path to the source HTML file (e.g. topic.src.html)")
    parser.add_argument(
        "-o",
        "--output",
        type=Path,
        default=None,
        help="Output single-file HTML path (defaults to replacing .src.html with .html)",
    )
    parser.add_argument(
        "--root",
        type=Path,
        default=None,
        help="Repository root directory used to resolve data-code-src and .ex-code-ref snippets",
    )
    parser.add_argument(
        "--source-context",
        type=int,
        default=DEFAULT_CONTEXT_LINES,
        help="Number of extra context lines included above and below each code snippet range (default: 6)",
    )
    parser.add_argument(
        "--no-inline-local",
        action="store_true",
        help="Skip inlining extra local relative <link rel='stylesheet'> and <script src> tags",
    )
    return parser


def default_output_path(src: Path) -> Path:
    name = src.name
    if name.endswith(".src.html"):
        return src.with_name(name[:-9] + ".html")
    return src.with_suffix(".compiled.html")


def main(argv: list[str] | None = None) -> int:
    args = build_arg_parser().parse_args(argv)
    src_path: Path = args.source
    out_path: Path = args.output if args.output is not None else default_output_path(src_path)

    try:
        compiled = compile_html(
            src_path,
            inline_local=not args.no_inline_local,
            source_root=args.root,
            context_lines=args.source_context,
        )
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(compiled, encoding="utf-8")
    except Exception as exc:  # noqa: BLE001
        print(f"build_explainer error: {exc}", file=sys.stderr)
        return 1

    size_kb = out_path.stat().st_size / 1024.0
    print(f"compiled {out_path} ({size_kb:.1f} KB)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
