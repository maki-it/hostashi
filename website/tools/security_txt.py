#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
"""Stamps and checks the built security.txt (RFC 9116) of hostashi.com.

The source website/docs/.well-known/security.txt has no "Expires": this
script adds it to the copy in the build, VALID_DAYS after the build. The
Website workflow also rebuilds every month, so the published date never
comes close to passing.

    python3 website/tools/security_txt.py website/site/.well-known/security.txt

It fails when a required field is missing or wrong. --now sets the build
time for tests.
"""

import sys
from datetime import datetime, timedelta, timezone
from pathlib import Path

# RFC 9116 recommends less than a year.
VALID_DAYS = 180
CANONICAL = "https://hostashi.com/.well-known/security.txt"


def parse_time(value: str) -> datetime:
    t = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if t.tzinfo is None:
        raise ValueError("no time zone")
    return t


def fields_of(text: str) -> tuple[dict[str, list[str]], list[str]]:
    fields: dict[str, list[str]] = {}
    errors = []
    for n, line in enumerate(text.splitlines(), 1):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        name, sep, value = line.partition(":")
        if not sep or not value.strip():
            errors.append(f"line {n}: not a field: {line!r}")
            continue
        fields.setdefault(name.strip().lower(), []).append(value.strip())
    return fields, errors


def stamp(text: str, now: datetime) -> str:
    """Replaces any Expires line with one VALID_DAYS after now."""
    lines = [l for l in text.splitlines() if not l.strip().lower().startswith("expires:")]
    exp = (now + timedelta(days=VALID_DAYS)).astimezone(timezone.utc).replace(microsecond=0)
    lines.append("Expires: " + exp.strftime("%Y-%m-%dT%H:%M:%SZ"))
    return "\n".join(lines) + "\n"


def check(text: str, now: datetime) -> list[str]:
    fields, errors = fields_of(text)
    if not fields.get("contact"):
        errors.append("Contact is missing")
    for c in fields.get("contact", []):
        if not c.startswith(("https://", "mailto:")):
            errors.append(f"Contact {c!r}: use https:// or mailto:")
    if fields.get("canonical") != [CANONICAL]:
        errors.append(f"Canonical must be {CANONICAL}")

    expires = fields.get("expires", [])
    if len(expires) != 1:
        errors.append("Expires must appear exactly once")
        return errors
    try:
        exp = parse_time(expires[0])
    except ValueError as e:
        errors.append(f"Expires {expires[0]!r}: {e}")
        return errors
    if not now < exp <= now + timedelta(days=365):
        errors.append(f"Expires {expires[0]} must lie within the next year")
    return errors


def main(argv: list[str]) -> int:
    args = list(argv)
    now = datetime.now(timezone.utc)
    if "--now" in args:
        i = args.index("--now")
        now = parse_time(args[i + 1])
        del args[i : i + 2]
    if len(args) != 1:
        print(__doc__, file=sys.stderr)
        return 2
    path = Path(args[0])
    text = stamp(path.read_text(encoding="utf-8"), now)
    errors = check(text, now)
    for e in errors:
        print(f"::error file={path}::security.txt: {e}")
    if errors:
        return 1
    path.write_text(text, encoding="utf-8")
    print(f"{path}: {text.strip().splitlines()[-1]}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
