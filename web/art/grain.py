"""The grain of the acrylic: src/assets/grain.webp, which every pane has over its tint (styles/app.css, --grain).

A sheet of acrylic that light is spread in has a grain too fine to be looked at, without which the blur behind it reads as
fog. White or black by how far a pixel is from the middle, and hardly there. Only what is fine is kept of the noise: with
what is coarse in it, the tile was seen again and again across a wide pane.

    python3 web/art/grain.py web/src/assets/grain.webp
"""

import sys

import numpy as np
from PIL import Image

SIDE = 128
rng = np.random.default_rng(8740)
n = rng.standard_normal((SIDE, SIDE))
# Less its own blur, round the edges as well, so that the tile has none.
f = np.fft.fftfreq(SIDE)
r = np.hypot(*np.meshgrid(f, f))
n = np.real(np.fft.ifft2(np.fft.fft2(n) * (1 - np.exp(-((r / 0.16) ** 2)))))
n /= np.abs(n).max()
# Eight steps are enough at this strength, and pack to a third.
a = np.round(np.abs(n) ** 1.2 * 8) / 8 * 12
g = np.where(n > 0, 255, 0)
Image.fromarray(np.dstack([g, a]).astype(np.uint8)).convert("RGBA").save(sys.argv[1], lossless=True, quality=100, method=6)
