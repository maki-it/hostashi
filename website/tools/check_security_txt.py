#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
"""Checks website/docs/.well-known/security.txt (RFC 9116).

Fails when a required field is missing, when "Expires" is not a valid date,
lies more than a year ahead, or passes within WARN_DAYS. The Docs workflow
runs this on pull requests and every week, so the file is renewed in time.

Usage: check_security_txt.py [path] [--now 2026-12-03T00:00:00Z]
"""

import sys
from datetime import datetime, timedelta, timezone
from pathlib import Path

WARN_DAYS = 30
MAX_AHEAD = timedelta(days=366)
CANONICAL = "https://hostashi.com/.well-known/security.txt"
DEFAULT = Path(__file__).resolve().parent.parent / "docs" / ".well-known" / "security.txt"


def parse_time(value: str) -> datetime:
    t = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if t.tzinfo is None:
        raise ValueError("no time zone")
    return t


def check(text: str, now: datetime) -> list[str]:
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

    if not fields.get("contact"):
        errors.append("Contact is missing")
    for c in fields.get("contact", []):
        if not c.startswith(("https://", "mailto:")):
            errors.append(f"Contact {c!r}: use https:// or mailto:")
    if CANONICAL not in fields.get("canonical", []):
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
    if exp > now + MAX_AHEAD:
        errors.append(f"Expires {expires[0]} is more than a year ahead")
    elif exp <= now:
        errors.append(f"Expires {expires[0]} has passed: renew it")
    elif exp <= now + timedelta(days=WARN_DAYS):
        errors.append(f"Expires {expires[0]} is less than {WARN_DAYS} days away: renew it")
    return errors


def main(argv: list[str]) -> int:
    path, now = DEFAULT, datetime.now(timezone.utc)
    args = list(argv)
    if "--now" in args:
        i = args.index("--now")
        now = parse_time(args[i + 1])
        del args[i : i + 2]
    if args:
        path = Path(args[0])
    errors = check(path.read_text(encoding="utf-8"), now)
    for e in errors:
        print(f"::error file={path}::security.txt: {e}")
    if not errors:
        print(f"{path}: ok")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
