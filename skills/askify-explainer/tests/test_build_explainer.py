import json
import re
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

import build_explainer  # noqa: E402


class BuildExplainerTest(unittest.TestCase):
    def test_compile_inlines_kit_and_local_assets(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "extra.css").write_text(".custom { color: red; }", encoding="utf-8")
            (root / "extra.js").write_text("window.__EXTRA__ = 1;", encoding="utf-8")
            src = root / "demo.src.html"
            src.write_text(
                '<!doctype html><html><head><!-- @kit:css -->'
                '<link rel="stylesheet" href="./extra.css" />'
                '<link rel="stylesheet" href="https://example.com/remote.css" />'
                '</head><body><h1>Hi</h1>'
                '<script src="./extra.js"></script><!-- @kit:js --></body></html>',
                encoding="utf-8",
            )
            out = root / "demo.html"
            rc = build_explainer.main([str(src), "-o", str(out)])
            self.assertEqual(rc, 0)
            html = out.read_text(encoding="utf-8")
            self.assertIn("--askify-ground", html)
            self.assertIn('data-density="deck"', html)
            self.assertIn("data-stepper", html)
            self.assertIn("stepperControllers", html)
            self.assertIn(".custom { color: red; }", html)
            self.assertIn("window.__EXTRA__ = 1;", html)
            self.assertIn("https://example.com/remote.css", html)
            self.assertNotIn('id="ex-source-bundle"', html)

    def test_compile_embeds_explicit_and_implicit_source_snippets(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp) / "repo"
            pkg = repo / "internal" / "demo"
            pkg.mkdir(parents=True)
            sample_lines = [f"line {i}: </script> safe" for i in range(1, 31)]
            (pkg / "service.go").write_text("\n".join(sample_lines) + "\n", encoding="utf-8")

            src = Path(tmp) / "explainer.src.html"
            src.write_text(
                '<!doctype html><html><head><!-- @kit:css --></head><body>'
                '<span class="ex-code-ref" data-code-src="internal/demo/service.go:5-8,20">service.go:5-8,20</span>'
                '<span class="ex-code-ref" data-code-src="internal/demo/service.go:5-8,20">dup</span>'
                '<span class="ex-code-ref">internal/demo/service.go:12-14</span>'
                '<span class="ex-code-ref">not-a-file.go:1-2</span>'
                '<!-- @kit:js --></body></html>',
                encoding="utf-8",
            )
            out = Path(tmp) / "explainer.html"
            rc = build_explainer.main([str(src), "-o", str(out), "--root", str(repo), "--source-context", "2"])
            self.assertEqual(rc, 0)
            html = out.read_text(encoding="utf-8")

            self.assertIn('data-code-id="src-0"', html)
            self.assertIn('data-code-id="src-1"', html)
            self.assertIn("ex-code-drawer", html)
            # Duplicate spec reuses src-0
            self.assertEqual(html.count('data-code-id="src-0"'), 2)

            match = re.search(
                r'<script type="application/json" id="ex-source-bundle">(.*?)</script>',
                html,
                re.DOTALL,
            )
            self.assertIsNotNone(match)
            raw_json = match.group(1)
            # Ensure closing script tags in source code are safely escaped
            self.assertNotIn("</script>", raw_json)
            entries = json.loads(raw_json.replace("<\\/", "</"))
            self.assertEqual(len(entries), 2)

            first = entries[0]
            self.assertEqual(first["path"], "internal/demo/service.go")
            self.assertEqual(first["language"], "go")
            self.assertEqual(len(first["hunks"]), 2)
            self.assertEqual(first["hunks"][0]["startLine"], 3)
            self.assertEqual(first["hunks"][0]["endLine"], 10)
            self.assertEqual(first["hunks"][0]["focusStart"], 5)
            self.assertEqual(first["hunks"][0]["focusEnd"], 8)
            self.assertIn("line 5: </script> safe", first["hunks"][0]["lines"])

            second = entries[1]
            self.assertEqual(second["hunks"][0]["focusStart"], 12)
            self.assertEqual(second["hunks"][0]["focusEnd"], 14)

    def test_source_path_escape_is_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "repo"
            root.mkdir()
            secret = Path(tmp) / "secret.txt"
            secret.write_text("top-secret", encoding="utf-8")

            src = Path(tmp) / "escape.src.html"
            src.write_text(
                '<!doctype html><html><head><!-- @kit:css --></head><body>'
                '<span class="ex-code-ref" data-code-src="../secret.txt:1">leak</span>'
                '<!-- @kit:js --></body></html>',
                encoding="utf-8",
            )
            out = Path(tmp) / "escape.html"
            rc = build_explainer.main([str(src), "-o", str(out), "--root", str(root)])
            self.assertEqual(rc, 1)

    def test_missing_source_returns_nonzero(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            missing = Path(tmp) / "nope.src.html"
            rc = build_explainer.main([str(missing)])
            self.assertEqual(rc, 1)


if __name__ == "__main__":
    unittest.main()
