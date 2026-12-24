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

    def test_missing_source_returns_nonzero(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            missing = Path(tmp) / "nope.src.html"
            rc = build_explainer.main([str(missing)])
            self.assertEqual(rc, 1)


if __name__ == "__main__":
    unittest.main()
