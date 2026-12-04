#!/usr/bin/env python3
"""Generate NetScope's 1024px application icon from its editable vector design."""
from math import cos, exp, pi, sin
from pathlib import Path
from PIL import Image, ImageDraw, ImageFilter

ROOT = Path(__file__).resolve().parents[1]
SIZE = 1024
SCALE = 3
CANVAS = SIZE * SCALE
CENTER = (512, 512)

# Deep blue, low-noise background with a restrained central illumination.
pixels = []
for y in range(SIZE):
    ty = y / (SIZE - 1)
    row = []
    for x in range(SIZE):
        dx = (x - 512) / 720
        dy = (y - 480) / 720
        glow = exp(-((dx * dx + dy * dy) / 0.52))
        edge = min(1.0, (dx * dx + dy * dy) * 0.55)
        row.append((
            max(0, min(255, int(4 + 3 * ty + 4 * glow - 2 * edge))),
            max(0, min(255, int(14 + 8 * ty + 17 * glow - 5 * edge))),
            max(0, min(255, int(34 + 18 * ty + 35 * glow - 8 * edge))),
        ))
    pixels.extend(row)
base = Image.new("RGB", (SIZE, SIZE))
base.putdata(pixels)
img = base.resize((CANVAS, CANVAS), Image.Resampling.LANCZOS).convert("RGBA")

def p(v):
    return int(round(v * SCALE))

def point(x, y):
    return (p(x), p(y))

# Soft light behind the radar sweep, rings and network nodes.
glow = Image.new("RGBA", (CANVAS, CANVAS), (0, 0, 0, 0))
gd = ImageDraw.Draw(glow)
# Radar sweep: a clean sector, intentionally limited to the upper-right quadrant.
angles = [(-55 + i * 27 / 72) * pi / 180 for i in range(73)]
sector = [point(*CENTER)] + [point(512 + 355 * cos(a), 512 + 355 * sin(a)) for a in angles]
gd.polygon(sector, fill=(25, 221, 192, 74))
# Sweep beam.
gd.line([point(*CENTER), point(512 + 350 * cos(-28*pi/180), 512 + 350 * sin(-28*pi/180))], fill=(42, 238, 207, 100), width=p(15))
# Ring glow.
for radius, width, color in [
    (348, 22, (20, 133, 255, 110)),
    (222, 17, (18, 145, 245, 72)),
    (130, 15, (31, 171, 255, 56)),
]:
    gd.ellipse((p(512-radius), p(512-radius), p(512+radius), p(512+radius)), outline=color, width=p(width))
# Network path and point glows.
network = [(318, 566), (492, 742), (704, 650)]
gd.line([point(*xy) for xy in network], fill=(28, 229, 221, 180), width=p(25), joint="curve")
for x, y in network:
    r = 40
    gd.ellipse((p(x-r), p(y-r), p(x+r), p(y+r)), fill=(20, 230, 219, 145))
# Core glow.
gd.ellipse((p(474), p(474), p(550), p(550)), fill=(28, 215, 255, 210))
glow = glow.filter(ImageFilter.GaussianBlur(p(28)))
img = Image.alpha_composite(img, glow)

# Crisp geometry on top of the glow.
d = ImageDraw.Draw(img)
# A faint inner vignette frame and three concentric radar rings.
for radius, width, color in [
    (348, 13, (25, 145, 255, 245)),
    (222, 9, (23, 135, 225, 188)),
    (130, 8, (25, 160, 238, 155)),
]:
    d.ellipse((p(512-radius), p(512-radius), p(512+radius), p(512+radius)), outline=color, width=p(width))
# Four cardinal ticks on the outside ring.
for a in (0, 90, 180, 270):
    rad = a * pi / 180
    x1, y1 = 512 + 340*cos(rad), 512 + 340*sin(rad)
    x2, y2 = 512 + 380*cos(rad), 512 + 380*sin(rad)
    d.line([point(x1, y1), point(x2, y2)], fill=(40, 206, 244, 245), width=p(13))
# Sweep beam and its sharp leading edge.
d.line([point(*CENTER), point(512 + 355*cos(-28*pi/180), 512 + 355*sin(-28*pi/180))], fill=(71, 244, 210, 230), width=p(5))
# Network route.
d.line([point(*xy) for xy in network], fill=(46, 222, 225, 255), width=p(9), joint="curve")
for x, y in network:
    r = 29
    d.ellipse((p(x-r), p(y-r), p(x+r), p(y+r)), fill=(53, 226, 229, 255), outline=(116, 251, 245, 255), width=p(2))
# Bright radar origin.
d.ellipse((p(494), p(494), p(530), p(530)), fill=(244, 253, 255, 255), outline=(103, 237, 255, 255), width=p(3))

# Reduce to the canonical 1024px source with high-quality antialiasing.
img = img.resize((SIZE, SIZE), Image.Resampling.LANCZOS).convert("RGB")
out = ROOT / "resources" / "icon.png"
out.parent.mkdir(parents=True, exist_ok=True)
img.save(out, format="PNG", optimize=True)
print(f"Wrote {out} ({out.stat().st_size:,} bytes)")
