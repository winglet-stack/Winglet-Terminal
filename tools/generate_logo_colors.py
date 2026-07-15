#!/usr/bin/env python3
"""Generate internal/tui/assets/logo_colors.txt from the reference PNG.

Color source of truth: Reference/Main Display Artwork/ArtDisplayHome.png
Run manually when emblem pixel art changes.
"""

from __future__ import annotations

from pathlib import Path

try:
    from PIL import Image
except ImportError as exc:  # pragma: no cover - dev helper
    raise SystemExit("install Pillow: pip install pillow") from exc

ROOT = Path(__file__).resolve().parents[1]
PNG = ROOT / "Reference" / "Main Display Artwork" / "ArtDisplayHome.png"
OUT = ROOT / "internal" / "tui" / "assets" / "logo_colors.txt"
SIZE = 24


def main() -> None:
    img = Image.open(PNG).convert("RGBA")
    if img.size != (SIZE, SIZE):
        raise SystemExit(f"expected {SIZE}x{SIZE} PNG, got {img.size[0]}x{img.size[1]}")

    lines: list[str] = []
    for y in range(SIZE):
        row: list[str] = []
        for x in range(SIZE):
            r, g, b, _a = img.getpixel((x, y))
            row.append(f"{r:02X}{g:02X}{b:02X}")
        lines.append(" ".join(row))

    OUT.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"wrote {OUT.relative_to(ROOT)}")


if __name__ == "__main__":
    main()
