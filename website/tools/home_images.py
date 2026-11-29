# SPDX-License-Identifier: AGPL-3.0-or-later
"""Make the start page's screenshots from the docs screenshots.

The docs screenshots are 2560 px wide (1280 px at device scale 2). On the
start page they are shown about 650 px wide, and a browser that shrinks
2560 px to 650 px blurs small text. This script stores each one cropped to
the 16:10 frame the start page shows and scaled with Lanczos to 1300 px (for
screens with device scale 2) and 650 px (scale 1); index.md picks them with
srcset. Run it after renewing the screenshots (npm run wiki-shots):

    python3 website/tools/home_images.py

Needs Pillow (pip install pillow); the website build does not.
"""

import pathlib

from PIL import Image, ImageFilter

ROOT = pathlib.Path(__file__).resolve().parents[2]
SRC = ROOT / "website" / "docs" / "docs" / "images"
OUT = ROOT / "website" / "docs" / "assets" / "home"
SHOTS = ["sites", "site-git", "backups", "firewall-bans"]
WIDTHS = [1300, 650]


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    for name in SHOTS:
        img = Image.open(SRC / f"{name}.png").convert("RGB")
        w = img.width
        img = img.crop((0, 0, w, min(img.height, w * 10 // 16)))
        for width in WIDTHS:
            height = round(img.height * width / img.width)
            small = img.resize((width, height), Image.Resampling.LANCZOS)
            small = small.filter(ImageFilter.UnsharpMask(radius=0.6, percent=60, threshold=2))
            small.save(OUT / f"{name}-{width}.png", optimize=True)
            print(f"{name}-{width}.png {width}x{height}")


if __name__ == "__main__":
    main()
