"""Draws the app's pictures: a name tag with the Telugu letter "na", the first letter of the name.

Run it from the project folder after changing something here: python build/icon.py
Needs Windows (for the Nirmala UI font) and Pillow. build.sh then puts the icon into the program.
"""
import math
import sys
from PIL import Image, ImageDraw, ImageFont

GREEN, DEEP, PAPER, SHADE, BRASS = (13, 107, 95), (8, 82, 73), (240, 247, 245), (196, 221, 214), (240, 168, 40)
FONT = "C:/Windows/Fonts/Nirmala.ttc"
BIG = 8  # draw this much larger, then shrink, for smooth edges


def letter(d, x, y, size, color):
    """Puts the middle of the letter's ink at x, y."""
    f = next(f for f in (ImageFont.truetype(FONT, round(size), index=i) for i in range(6)) if f.getname() == ("Nirmala UI", "Bold"))
    a, b, c, e = d.textbbox((0, 0), "న", font=f)
    d.text((x - (a + c) / 2, y - (b + e) / 2), "న", font=f, fill=color)


def tag(u, small=False):
    """The tag alone, 160 by 200 units of u pixels, hole at the top."""
    m = Image.new("RGBA", (round(160 * u), round(200 * u)))
    d = ImageDraw.Draw(m)
    r = 20
    pts = [(10 + r, 200 - 10 - r), (150 - r, 200 - 10 - r), (150 - r, 62), (104 - r / 2, 10 + r), (56 + r / 2, 10 + r), (10 + r, 62)]
    d.polygon([(x * u, y * u) for x, y in pts], fill=PAPER)
    for i, p in enumerate(pts):  # round corners
        q = pts[(i + 1) % len(pts)]
        d.line([(p[0] * u, p[1] * u), (q[0] * u, q[1] * u)], fill=PAPER, width=round(2 * r * u))
        d.ellipse([(p[0] - r) * u, (p[1] - r) * u, (p[0] + r) * u, (p[1] + r) * u], fill=PAPER)
    h = 15 if small else 11
    d.ellipse([(80 - h) * u, (38 - h) * u, (80 + h) * u, (38 + h) * u], fill=GREEN)
    if small:  # the letter would only be a blur
        d.rounded_rectangle([34 * u, 88 * u, 126 * u, 112 * u], 12 * u, fill=BRASS)
        d.rounded_rectangle([34 * u, 134 * u, 100 * u, 158 * u], 12 * u, fill=GREEN)
    else:
        letter(d, 80 * u, 106 * u, 108 * u, GREEN)
        d.rounded_rectangle([40 * u, 164 * u, 120 * u, 174 * u], 5 * u, fill=BRASS)
    return m


def hang(m, u, x, y, scale, tilt):
    """Hangs the tag with its middle at x, y from the top edge of the picture."""
    t = tag(u * scale).rotate(-tilt, Image.BICUBIC, expand=True)
    m.alpha_composite(t, (round(x * u - t.width / 2), round(y * u - t.height / 2)))
    r = math.radians(tilt)
    hx, hy = x + 62 * scale * math.sin(r), y - 62 * scale * math.cos(r)
    d = ImageDraw.Draw(m)
    w = 7 * scale
    d.line([((hx + 5) * u, 0), (hx * u, hy * u)], fill=BRASS, width=round(w * u))
    d.ellipse([(hx - w / 2) * u, (hy - w / 2) * u, (hx + w / 2) * u, (hy + w / 2) * u], fill=BRASS)


def icon(size):
    u = size * BIG / 256
    m = Image.new("RGBA", (size * BIG,) * 2, GREEN)
    if size < 40:
        t = tag(u * .98, True)
        m.alpha_composite(t, (round(128 * u - t.width / 2), round(128 * u - t.height / 2)))
    else:
        hang(m, u, 126, 144, .97, 8)
    edge = 0 if size < 40 else 8 * u
    cut = Image.new("L", m.size)
    ImageDraw.Draw(cut).rounded_rectangle([edge, edge, m.width - edge - 1, m.height - edge - 1], 56 * u, fill=255)
    m.putalpha(cut)
    return m.resize((size, size), Image.LANCZOS)


def side(w, h):
    """The picture beside the text in the setup."""
    u = w * 4 / 191
    m = Image.new("RGBA", (w * 4, h * 4), GREEN)
    ImageDraw.Draw(m).rectangle([0, 272 * u, w * 4, h * 4], fill=DEEP)
    hang(m, u, 94, 158, .84, 7)
    return m.convert("RGB").resize((w, h), Image.LANCZOS)


if __name__ == "__main__":
    to = sys.argv[1] + "/" if len(sys.argv) > 1 else ""
    sizes = [16, 20, 24, 32, 48, 64, 256]
    icons = [icon(s) for s in sizes]
    icons[-1].save(to + "build/icon.ico", sizes=[(s, s) for s in sizes], append_images=icons[:-1])
    icon(96).save(to + "web/icon.png")
    for dpi, size in ((96, (191, 362)), (120, (239, 453)), (144, (286, 543))):
        side(*size).quantize(256).save(f"{to}installer/side-{dpi}.bmp")
