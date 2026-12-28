"""Render the MeshBridge icon files for Windows from icon.svg and icon-small.svg.

Writes ../build/appicon.png (512 px) and ../build/windows/icon.ico, which Wails puts into the program.
Run it after changing an SVG and commit the results. Needs Playwright with Chromium, like the browser tests.

    python desktop/icon/generate.py [output directory]
"""

import struct
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

HERE = Path(__file__).resolve().parent
SIZES = (16, 20, 24, 32, 40, 48, 64, 128, 256)
SMALL_UP_TO = 32
APP_ICON = 512


def render(page, size):
    """Return the icon as PNG bytes with a transparent background."""
    svg = (HERE / ("icon-small.svg" if size <= SMALL_UP_TO else "icon.svg")).read_text(encoding="utf-8")
    page.set_viewport_size({"width": size, "height": size})
    page.set_content(f"<style>body{{margin:0}}svg{{display:block;width:{size}px;height:{size}px}}</style>{svg}")
    return page.screenshot(omit_background=True)


def ico(images):
    """Pack {size: PNG bytes} into one .ico file (PNG entries, supported since Windows Vista)."""
    offset = 6 + 16 * len(images)
    entries = b""
    for size, png in images.items():
        entries += struct.pack("<BBBBHHII", size % 256, size % 256, 0, 0, 1, 32, len(png), offset)
        offset += len(png)
    return struct.pack("<HHH", 0, 1, len(images)) + entries + b"".join(images.values())


def main():
    out = Path(sys.argv[1]) if len(sys.argv) > 1 else HERE.parent / "build"
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch()
        page = browser.new_page()
        images = {size: render(page, size) for size in SIZES}
        app_icon = render(page, APP_ICON)
        browser.close()
    (out / "windows").mkdir(parents=True, exist_ok=True)
    (out / "appicon.png").write_bytes(app_icon)
    (out / "windows" / "icon.ico").write_bytes(ico(images))


if __name__ == "__main__":
    main()
