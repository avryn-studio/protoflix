"""The film of the flames, closed on itself: out/g*.png -> the TV's fire_flames.mp4.

The two moments that look most alike are found near both ends, and the first melts into the second in light, not in
stored values, so that the fire does not dim. Needs numpy, Pillow and ffmpeg.   python loop.py [crf]"""
import subprocess, sys
from pathlib import Path
import numpy as np
from PIL import Image

here = Path(__file__).parent
out, to = here / 'out', here / '../../tv/src/main/res/raw/fire_flames.mp4'
files = sorted(out.glob('g?????.png'))
FADE, SPAN = 20, 150

def small(f): return np.asarray(Image.open(f).convert('RGB').resize((100, 77), Image.BOX), dtype=np.float32).ravel() / 255

n = len(files)
head = np.stack([small(f) for f in files[:SPAN + FADE]])
tail = np.stack([small(f) for f in files[n - SPAN - FADE:]])
apart = ((head ** 2).sum(1)[:, None] + (tail ** 2).sum(1)[None] - 2 * head @ tail.T) / head.shape[1]
runs = sum(apart[k:k + SPAN, k:k + SPAN] for k in range(FADE)) / FADE
a, b = divmod(int(runs.argmin()), SPAN)
best = float(runs.min()), a, b
typical = float(((head[:FADE] - tail[:FADE]) ** 2).mean())
a, b = best[1], n - SPAN - FADE + best[2]
count = b - a
print(f'{n} pictures; loop from {a} to {b}, {count / 30:.2f} s; difference {best[0]:.5f} (by chance {typical:.5f})', flush=True)

w, h = Image.open(files[0]).size
p = subprocess.Popen(['ffmpeg', '-v', 'error', '-y', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-s', f'{w}x{h}', '-r', '30', '-i', '-',
    '-t', f'{count / 30:.4f}', '-vf', 'scale=out_color_matrix=bt709:out_range=tv,format=yuv420p',
    '-c:v', 'libx264', '-threads', '4', '-preset', 'slow', '-crf', sys.argv[1] if len(sys.argv) > 1 else '23', '-g', '60', '-bf', '2',
    '-colorspace', 'bt709', '-color_primaries', 'bt709', '-color_trc', 'bt709', '-color_range', 'tv',
    '-movflags', '+faststart', str(to)], stdin=subprocess.PIPE)
# A tall flame goes out before the arch, which would cut it; the smoke alone goes on. Heights as on a screen 1920 × 1080,
# where FRAME (HearthRenderer.kt) puts the film.
sx = (0.22170 + 0.55661 * (np.arange(w) + 0.5) / w) * 1920
sy = 1080 - (0.21045 + 0.76464 * (1 - (np.arange(h) + 0.5) / h)) * 1080
arch = 120 + 90 * ((sx - 960) / 670) ** 2
k = ((sy[:, None] - arch[None] - 25) / 230).clip(0, 1)
over = ((1 - k * k * (3 - 2 * k)) / (0.13 * 255) ** 2)[..., None].astype(np.float32)

def load(i):
    x = np.asarray(Image.open(files[i]).convert('RGB'), dtype=np.float32)
    return x / np.sqrt(1 + over * x.max(2, keepdims=True) ** 2)

for i in range(count):
    x = load(a + i)
    if i < FADE:
        t = (i + 1) / (FADE + 1)
        t = t * t * (3 - 2 * t)
        x = np.sqrt((1 - t) * load(b + i) ** 2 + t * x ** 2)
    p.stdin.write((x + 0.5).clip(0, 255).astype(np.uint8).tobytes())
p.stdin.close()
sys.exit(p.wait())
