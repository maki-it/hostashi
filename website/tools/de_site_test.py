# SPDX-License-Identifier: AGPL-3.0-or-later
"""Tests for de_site.py:  python3 -m unittest website/tools/de_site_test.py"""

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import de_site  # noqa: E402


class CheckTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        self.en, self.de = root / "docs", root / "de"
        (self.en / "docs").mkdir(parents=True)
        (self.de / "docs").mkdir(parents=True)
        self.old = de_site.EN, de_site.DE
        de_site.EN, de_site.DE = self.en, self.de
        self.write_en("index.md", "# Home\n")
        self.write_en("docs/Sites.md", "# Sites\n\nText.\n")
        self.write_en("docs/Security.md", "# Security\n")  # English only
        self.set_pending([])

    def tearDown(self):
        de_site.EN, de_site.DE = self.old
        self.tmp.cleanup()

    def write_en(self, page, text):
        (self.en / page).write_text(text, encoding="utf-8")

    def write_de(self, page, text, source=None):
        h = de_site.source_hash(self.en / page) if source is None else source
        (self.de / page).write_text(f"---\nsource_hash: {h}\n---\n\n{text}", encoding="utf-8")

    def set_pending(self, pages):
        (self.de / "pending.json").write_text(json.dumps(pages), encoding="utf-8")

    def test_complete(self):
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n\nText.\n")
        self.assertEqual(de_site.check(), [])

    def test_missing_page(self):
        self.write_de("index.md", "# Start\n")
        errors = de_site.check()
        self.assertEqual(len(errors), 1)
        self.assertIn("docs/docs/Sites.md has no German version", errors[0])

    def test_pending_page(self):
        self.write_de("index.md", "# Start\n")
        self.set_pending(["docs/Sites.md"])
        self.assertEqual(de_site.check(), [])

    def test_pending_but_translated(self):
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n")
        self.set_pending(["docs/Sites.md"])
        self.assertIn("remove it from the list", "\n".join(de_site.check()))

    def test_outdated(self):
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n")
        self.write_en("docs/Sites.md", "# Sites\n\nMore text.\n")
        errors = de_site.check()
        self.assertEqual(len(errors), 1)
        self.assertIn("source_hash: " + de_site.source_hash(self.en / "docs/Sites.md"), errors[0])

    def test_missing_hash(self):
        self.write_de("index.md", "# Start\n")
        (self.de / "docs/Sites.md").write_text("# Sites\n", encoding="utf-8")
        self.assertIn("source_hash missing", "\n".join(de_site.check()))

    def test_orphan(self):
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n")
        (self.de / "docs/Old.md").write_text("# Alt\n", encoding="utf-8")
        self.assertIn("de/docs/Old.md has no English page", "\n".join(de_site.check()))

    def test_english_only_needs_no_translation(self):
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n")
        self.assertNotIn("Security", "\n".join(de_site.check()))

    def test_unknown_pending(self):
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n")
        self.set_pending(["docs/Gone.md"])
        self.assertIn("is not an English page", "\n".join(de_site.check()))


class HeadingsTest(CheckTest):
    def test_headings_need_english_anchors(self):
        self.write_en("docs/Sites.md", "# Sites\n\n## Create a site\n\n```sh\n## not a heading\n```\n\n### `upgrade` and more\n")
        self.write_de("index.md", "# Start\n")
        self.write_de("docs/Sites.md", "# Sites\n\n## Site anlegen\n\n### `upgrade` und mehr\n")
        self.assertIn("Expected ['create-a-site', 'upgrade-and-more']", "\n".join(de_site.check()))
        self.write_de("docs/Sites.md", "# Sites\n\n## Site anlegen {#create-a-site}\n\n### `upgrade` und mehr {#upgrade-and-more}\n")
        self.assertEqual(de_site.check(), [])

    def test_duplicate_and_explicit_english_ids(self):
        self.write_en("docs/Sites.md", "# Sites\n\n## Notes\n\n## Notes\n\n## Language {#lang}\n")
        self.assertEqual(de_site.english_ids(self.en / "docs/Sites.md"), ["notes", "notes_1", "lang"])


class HelpersTest(unittest.TestCase):
    def test_pending_note_below_heading(self):
        out = de_site.with_pending_note("---\ntitle: x\n---\n\n# Sites\n\nText.\n")
        self.assertTrue(out.startswith("---\ntitle: x\n---\n\n# Sites\n"))
        self.assertLess(out.index("# Sites"), out.index("Noch nicht übersetzt"))
        self.assertLess(out.index("Noch nicht übersetzt"), out.index("Text."))

    def test_nav(self):
        nav = [{"Home": "index.md"}, {"Sites": [{"Sites": "docs/Sites.md"}, {"API": "docs/api/index.md"}]}]
        titles = {"Home": "Start", "Sites": "Sites", "API": "API (Englisch)"}
        missing = set()
        out = de_site.german_nav(nav, titles, {"index.md", "docs/Sites.md"}, missing)
        self.assertEqual(missing, set())
        self.assertEqual(out, [{"Start": "index.md"}, {"Sites": [{"Sites": "docs/Sites.md"}, {"API (Englisch)": "/docs/api/"}]}])
        de_site.german_nav([{"New": "docs/New.md"}], titles, set(), missing)
        self.assertEqual(missing, {"New"})

    def test_toml_value(self):
        self.assertEqual(de_site.toml_value({"a": [1, True, "ü\""]}), '{ "a" = [1, true, "ü\\""] }')


if __name__ == "__main__":
    unittest.main()
