#!/usr/bin/env python3
"""Compile a lightweight *.src.html explainer into a self-contained single-file HTML.

Replaces:
  - <!-- @kit:css --> with assets/explainer-kit.css wrapped in <style>...</style>
  - <!-- @kit:js -->  with assets/explainer-kit.js wrapped in <script>...</script>
  - Optional local relative <link rel="stylesheet" href="..."> and
    <script src="..."></script> references (when --inline-local is enabled)

Exit codes:
  0: compiled successfully
  1: missing input, invalid relative reference, or I/O error
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

SKILL_DIR = Path(__file__).resolve().parent.parent
KIT_CSS_PATH = SKILL_DIR / "assets" / "explainer-kit.css"
KIT_JS_PATH = SKILL_DIR / "assets" / "explainer-kit.js"

LINK_CSS_RE = re.compile(
    r'<link\s+[^>]*rel=["\']stylesheet["\'][^>]*href=["\']([^"\']+)["\'][^>]*/?>',
    re.IGNORECASE,
)
SCRIPT_SRC_RE = re.compile(
    r'<script\s+[^>]*src=["\']([^"\']+)["\'][^>]*>\s*</script>',
    re.IGNORECASE,
)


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


def compile_html(src_path: Path, inline_local: bool = True) -> str:
    """Read src_path, inject kit CSS/JS markers, and optionally inline local CSS/JS files."""
    if not src_path.is_file():
        raise FileNotFoundError(f"source HTML not found: {src_path}")
    if not KIT_CSS_PATH.is_file() or not KIT_JS_PATH.is_file():
        raise FileNotFoundError(f"explainer kit assets missing under {SKILL_DIR / 'assets'}")

    html = src_path.read_text(encoding="utf-8")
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
        compiled = compile_html(src_path, inline_local=not args.no_inline_local)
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
