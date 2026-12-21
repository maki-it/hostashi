#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
"""The German version of hostashi.com (ADR-0093).

The German site is a second Zensical project that builds into site/de/.
Its sources are in website/de/ with the same paths as website/docs/, so
the language selector stays on the same page.

    python3 website/tools/de_site.py check     # translations complete and current
    python3 website/tools/de_site.py prepare   # zensical.de.toml + shared files

check fails when an English page has no German page and is not listed in
de/pending.json, when a German page has no English page, or when the
"source_hash" in a German page's front matter is not the hash of its
English page (the message prints the expected hash), or when a German
page's headings (h2 to h6) do not carry the anchors of the English
headings in the same order: '## Voraussetzungen {#requirements}'. Links
with an anchor and the language selector then work in both languages.

prepare writes website/zensical.de.toml from website/zensical.toml and
de/nav.toml (German titles) and puts the German sources together in
website/.de-build/: the German pages, the shared assets, styles, scripts
and screenshots, and for each page still pending the English page with a
note that it is not translated yet. The English-only pages and the API
reference stay on the English site; the German navigation links there.
Both outputs are ignored by Git. Build the English site first: its build
replaces site/, the German one writes site/de/.
"""

import hashlib
import json
import os
import re
import shutil
import sys
import tomllib
import unicodedata
from pathlib import Path

WEBSITE = Path(__file__).resolve().parent.parent
EN = WEBSITE / "docs"
DE = WEBSITE / "de"

# Pages that stay English on the German site: the project's own policy
# pages (included from the repository root) and the maintainers' notes.
# The API reference (docs/api/) is generated and stays English as well.
ENGLISH_ONLY = {
    "docs/Security.md",
    "docs/Contributing.md",
    "docs/Code-of-conduct.md",
    "docs/Releases.md",
}

# Copied from docs/ into the German build sources.
SHARED = ["assets", "stylesheets", "javascripts", "docs/images"]

BUILD = WEBSITE / ".de-build"

PENDING_NOTE = """
<div class="admonition note" markdown>
<p class="admonition-title">Noch nicht übersetzt</p>

Diese Seite gibt es noch nicht auf Deutsch. Hier steht die englische Fassung.

</div>
"""

HASH_LEN = 12


def source_hash(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()[:HASH_LEN]


def english_pages() -> list[str]:
    pages = ["index.md"]
    pages += sorted(
        p.relative_to(EN).as_posix()
        for p in (EN / "docs").glob("*.md")
    )
    return [p for p in pages if p not in ENGLISH_ONLY]


def german_pages() -> list[str]:
    pages = []
    if (DE / "index.md").exists():
        pages.append("index.md")
    pages += sorted(p.relative_to(DE).as_posix() for p in (DE / "docs").glob("*.md"))
    return pages


def front_matter(path: Path) -> dict[str, str]:
    text = path.read_text(encoding="utf-8")
    m = re.match(r"---\n(.*?)\n---\n", text, re.S)
    if not m:
        return {}
    out = {}
    for line in m.group(1).splitlines():
        k, sep, v = line.partition(":")
        if sep and not line.startswith(" "):
            out[k.strip()] = v.strip().strip("\"'")
    return out


HEADING = re.compile(r"^(#{2,6})\s+(.*?)\s*$")
EXPLICIT_ID = re.compile(r"\s*\{[^}]*#([\w-]+)[^}]*\}\s*$")


def slugify(text: str) -> str:
    """Python-Markdown's toc slug, as Zensical uses it."""
    text = re.sub(r"`([^`]*)`", r"\1", text)
    text = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", text)
    text = unicodedata.normalize("NFKD", text).encode("ascii", "ignore").decode("ascii")
    text = re.sub(r"[^\w\s-]", "", text).strip().lower()
    return re.sub(r"[-\s]+", "-", text)


def headings(path: Path) -> list[tuple[str, str | None]]:
    """(text, explicit id or None) of the h2 to h6 headings outside code blocks."""
    out, fence = [], None
    for line in path.read_text(encoding="utf-8").splitlines():
        m = re.match(r"^\s*(`{3,}|~{3,})", line)
        if m:
            if fence is None:
                fence = m.group(1)[0]
            elif m.group(1)[0] == fence:
                fence = None
            continue
        if fence:
            continue
        h = HEADING.match(line)
        if h:
            text = h.group(2)
            e = EXPLICIT_ID.search(text)
            out.append((text, e.group(1) if e else None))
    return out


def english_ids(path: Path) -> list[str]:
    ids, seen = [], {}
    for text, explicit in headings(path):
        slug = explicit or slugify(text)
        n = seen.get(slug, 0)
        seen[slug] = n + 1
        ids.append(slug if n == 0 else f"{slug}_{n}")
    return ids


def pending() -> list[str]:
    return json.loads((DE / "pending.json").read_text(encoding="utf-8"))


def check() -> list[str]:
    errors = []
    en = english_pages()
    de = set(german_pages())
    todo = pending()
    if todo != sorted(set(todo)):
        errors.append("de/pending.json: keep the list sorted and without duplicates")
    for page in todo:
        if page not in en:
            errors.append(f"de/pending.json: {page} is not an English page that needs a translation")
        if page in de:
            errors.append(f"de/pending.json: de/{page} exists, remove it from the list")
    for page in en:
        if page in de:
            want = source_hash(EN / page)
            got = front_matter(DE / page).get("source_hash", "")
            if got != want:
                errors.append(
                    f"de/{page}: translated from another version of docs/{page} "
                    f"(source_hash {got or 'missing'}). Update the German text, "
                    f"then set source_hash: {want}"
                )
            de_ids = [i for _, i in headings(DE / page)]
            en_ids = english_ids(EN / page)
            if de_ids != en_ids:
                errors.append(
                    f"de/{page}: the headings must match docs/{page}, each with the "
                    f"English anchor, such as '## Titel {{#{en_ids[0] if en_ids else 'id'}}}'. "
                    f"Expected {en_ids}, found {de_ids}"
                )
        elif page not in todo:
            errors.append(f"docs/{page} has no German version: add de/{page} (ADR-0093)")
    for page in sorted(de):
        if page not in en:
            errors.append(f"de/{page} has no English page docs/{page}")
    return errors


# --- prepare ----------------------------------------------------------------


def toml_value(v) -> str:
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        return repr(v)
    if isinstance(v, str):
        return json.dumps(v, ensure_ascii=False)
    if isinstance(v, list):
        return "[" + ", ".join(toml_value(x) for x in v) + "]"
    if isinstance(v, dict):
        return "{ " + ", ".join(f"{json.dumps(k)} = {toml_value(x)}" for k, x in v.items()) + " }"
    raise TypeError(f"cannot write {type(v).__name__} as TOML")


def german_nav(nav, titles: dict[str, str], built: set[str], missing: set[str]):
    out = []
    for entry in nav:
        ((title, target),) = entry.items()
        de_title = titles.get(title)
        if de_title is None:
            missing.add(title)
            de_title = title
        if isinstance(target, list):
            out.append({de_title: german_nav(target, titles, built, missing)})
        elif target in built:
            out.append({de_title: target})
        else:
            # English only or generated (API): link the English page.
            url = "/" + re.sub(r"(index)?\.md$", "", target)
            out.append({de_title: url})
    return out


def with_pending_note(text: str) -> str:
    """The English page with the note below its first heading."""
    m = re.search(r"^# .*\n", text, re.M)
    if not m:
        return PENDING_NOTE.lstrip() + "\n" + text
    return text[: m.end()] + PENDING_NOTE + text[m.end():]


def assemble() -> set[str]:
    if BUILD.exists():
        shutil.rmtree(BUILD)
    for rel in SHARED:
        shutil.copytree(EN / rel, BUILD / rel)
    built = set()
    for page in german_pages():
        (BUILD / page).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(DE / page, BUILD / page)
        built.add(page)
    for page in pending():
        text = (EN / page).read_text(encoding="utf-8")
        (BUILD / page).parent.mkdir(parents=True, exist_ok=True)
        (BUILD / page).write_text(with_pending_note(text), encoding="utf-8")
        built.add(page)
    return built


def prepare() -> list[str]:
    errors = check()
    if errors:
        return errors
    en_cfg = tomllib.loads((WEBSITE / "zensical.toml").read_text(encoding="utf-8"))
    de_cfg = tomllib.loads((DE / "nav.toml").read_text(encoding="utf-8"))
    project = en_cfg["project"]
    missing: set[str] = set()
    built = assemble()
    project["nav"] = german_nav(project["nav"], de_cfg["titles"], built, missing)
    if missing:
        return [f"de/nav.toml: no German title for {t!r}" for t in sorted(missing)]
    for key, value in de_cfg["project"].items():
        project[key] = value
    project["docs_dir"] = ".de-build"
    project["site_dir"] = "site/de"
    project["theme"]["language"] = "de"
    for palette, name in zip(project["theme"]["palette"], de_cfg["palette_names"], strict=True):
        palette["toggle"]["name"] = name
    lines = [
        "# Generated by website/tools/de_site.py prepare from zensical.toml and",
        "# de/nav.toml. Do not edit; ignored by Git (ADR-0093).",
        "[project]",
    ]
    lines += [f"{json.dumps(k)} = {toml_value(v)}" for k, v in project.items()]
    (WEBSITE / "zensical.de.toml").write_text("\n".join(lines) + "\n", encoding="utf-8")
    return []


def main() -> int:
    cmd = sys.argv[1] if len(sys.argv) == 2 else ""
    if cmd == "check":
        errors = check()
    elif cmd == "prepare":
        errors = prepare()
    else:
        print(__doc__, file=sys.stderr)
        return 2
    for e in errors:
        print(f"::error::{e}" if "GITHUB_ACTIONS" in os.environ else e)
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
