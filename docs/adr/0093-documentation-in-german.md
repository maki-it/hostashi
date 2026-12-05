# ADR-0093 The documentation and website in German

**Status:** Accepted (Kim, 2026-12-05). **Date drafted:** 2026-12-05. **Decides:** Kim. **Related:** ADR-0012 (language of code and documentation, changed in part by this ADR), ADR-0071 (panel in English and German), ADR-0079 (website and documentation with Zensical).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants the user documentation in German as well (2026-12-05) [V: Kim, thread].
- ADR-0012 makes public documentation English. The panel and its emails have been English and German since ADR-0071, with a glossary and du-form in `web/src/locales/README.md` [V].
- `hostashi.com` is one Zensical project in `website/`: the start page `index.md` (template `overrides/home.html`), the privacy page (already German and English on one page), 50 user documentation pages in `docs/docs/` (about 43,000 words with the API pages) and the API reference in `docs/docs/api/`, which `website/tools/api_reference.py` generates from `api/openapi.json` [V: `website/`, 2026-12-05].
- Zensical 0.1.5 is the newest release [V: PyPI, 2026-12-05]. A Zensical project has exactly one language (`theme.language`); there is no built-in build of several languages from one project. A language selector in the header lists sites given in `extra.alternate` (`name`, `link`, `lang`) [V: zensical.org/docs/setup/language, 2026-12-05].
- When the user picks a language, the theme's script loads the other site's `sitemap.xml` and opens the page with the same path there, if it exists; otherwise the other site's start page [V: `zensical_ui` bundle of 0.1.5, functions around `sitemap.xml` and `link[rel=alternate][hreflang]`].
- The panel links to the documentation from two places (`DOCS_URL` in `web/src/Shell.tsx`, `metricsDocsUrl` in `web/src/metrics.ts`) and from a few Go files [V: grep, 2026-12-05].
- Docs pages are almost always written by Claude threads in the same PR as the feature [A].

## Decision 1: what gets a German version

**The start page and all user documentation pages.** The API reference stays English: it is generated from the OpenAPI description, its readers are developers, and a translation would need German descriptions in `openapi.json` [A]. The German navigation links to the English API pages. The privacy page stays as it is (already both languages).

ADR-0012 changes to: public documentation and the website are English and German; English is the source, German a maintained translation. Code, comments, commit messages, issues, ADRs and planning documents stay English.

## Decision 2: how the German site is built

| Option | Pro | Contra |
|--------|-----|--------|
| **A. A second Zensical project for German, built into `/de/` of the same site** | Uses only what Zensical has; same paths, so the language selector stays on the page; one build job, one branch, one site | Two configuration files whose navigation must match |
| B. Translate in a Markdown plugin or at build time (one project, `[de]` blocks inside each page) | One file per page | Not supported by Zensical; the theme sets one `lang` per document; pages get long and hard to review |
| C. A separate site `de.hostashi.com` | Clean separation | DNS, certificate and a second Git deploy; nothing gained over A |

**Option A.**

- **Layout.** German sources in `website/de/` with the same structure as `website/docs/`: `de/index.md`, `de/docs/*.md`. Images are not copied: German pages use the English screenshots (`../../docs/images/…`, rewritten at build time) until German screenshots exist [A: `npm run wiki-shots` can later take them with the panel in German].
- **Configuration.** `website/zensical.de.toml` with `theme.language = "de"`, `site_url = "https://hostashi.com/de/"`, `site_dir = "site/de"`, the same theme settings and a German navigation. A small script (`website/tools/nav_check.py`) fails when both navigations do not list the same pages in the same order, so only the titles differ.
- **Language selector.** Both projects get `extra.alternate` with English (`/`) and Deutsch (`/de/`). `hostashi.com/` stays English; there is no redirect by browser language (caches and search engines stay simple) [A].
- **Build.** `website.yml` and the check in `docs.yml` run `zensical build --strict` for both configuration files; the German output lands in `site/de/` and is published in the same `website` branch. No change on the server [V: ADR-0079 deploy is a static site of the whole branch].
- **Panel links.** For accounts that use German, the panel links to `/de/docs/…` (one helper next to `DOCS_URL`) [A: small UI change, own PR].

## Decision 3: keeping both languages in step

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Required in the same PR** | Both languages are always equally current; matches the rule for panel texts (ADR-0071) | Every docs change costs a translation |
| B. English fallback | Feature PRs are never held up | German pages silently go stale; someone has to catch up |

**A**, chosen by Kim (thread, 2026-12-05). Docs PRs are mostly written by Claude threads, so the translation costs little there [A].

- Every German page names the English source it was translated from in its front matter: `source_hash:` with the first 12 hex digits of the SHA-256 of the English file.
- `website/tools/translation_check.py` runs in `docs.yml` and fails when an English page has no German page, a German page has no English page, or a `source_hash` does not match. Its message names the pages and prints the new hash. A typo fix that does not change the meaning only needs the hash updated.
- The German style follows the panel: du-form and the glossary of `web/src/locales/README.md`, so the docs use the same words as the buttons.
- markdownlint, lychee and REUSE cover `website/de/` like the English pages.

## Consequences

- No change to Hostashi itself apart from the panel links; no new `os/exec` exception, no migration.
- Every future docs PR edits two files per page; `CONTRIBUTING.md` and the PR template say so.
- Search is per language: the German site only finds German pages (and nothing in the API reference) [A].
- The build takes about twice as long [E: the English build takes under a minute].
- The first translation is about 40,000 words. It goes page group by page group (start page and getting started, sites, server) after the English review of 2026-12-05 has landed [E: 4–5 PRs].
- Rough order: (1) this ADR, (2) German project, checks and the start page, (3) to (5) the page groups, (6) panel links [E: 6 PRs].

## Implementation notes

- The theme's own language selector cannot keep the page when one language is served from the site root: its handler finds the English site as a prefix of every address and falls back to the start page [V: local test with Zensical 0.1.5, 2026-12-05]. `website/docs/javascripts/language.js` does it instead: it swaps the `/de/` prefix, checks that the page exists and otherwise opens the other language's start page.
- The German configuration is generated: `website/tools/de_site.py prepare` writes `zensical.de.toml` from `zensical.toml` and `website/de/nav.toml` (German titles, fails on a missing one), so theme settings cannot drift and both navigations always list the same pages.
- Only for the first translation, `website/de/pending.json` lists the English pages not translated yet. The German site shows them in English with a note, and the check accepts them. The list only shrinks; once it is empty, every docs PR carries both languages.
