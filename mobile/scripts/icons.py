# Иконки «Тихо» (python3 scripts/icons.py assets): сфера из мудборда (радиальные пятна поверх #D5E8E4) — PNG без сторонних библиотек.
import math, struct, sys, zlib

def png(path, w, h, px, rgb=False):
    raw = bytearray()
    for y in range(h):
        raw.append(0)
        for x in range(w):
            p = px(x, y)
            raw += bytes(p[:3] if rgb else p)
    def chunk(t, d): return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d) & 0xffffffff)
    data = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2 if rgb else 6, 0, 0, 0)) \
        + chunk(b'IDAT', zlib.compress(bytes(raw), 9)) + chunk(b'IEND', b'')
    open(path, 'wb').write(data)

def hexc(s): return tuple(int(s[i:i+2], 16) for i in (1, 3, 5))
BG, BASE = hexc('#22313A'), hexc('#D5E8E4')
SPOTS = [  # центр (доли сферы), радиус, цвет, непрозрачность — как в CSS мудборда
    (0.30, 0.65, 0.62, hexc('#AE86DE'), 1.0),
    (0.72, 0.40, 0.62, hexc('#3ED598'), 1.0),
    (0.50, 0.20, 0.55, hexc('#69D1E4'), 1.0),
    (0.30, 0.25, 0.38, (255, 255, 255), 0.7),
]

def orb_color(u, v):
    c = list(BASE)
    for cx, cy, r, col, op in SPOTS:
        d = math.hypot(u - cx, v - cy) / r
        a = max(0.0, 1 - d) ** 1.2 * op
        c = [c[i] * (1 - a) + col[i] * a for i in range(3)]
    return c

def make(size, orb_frac, bg, mono=False):
    R = size * orb_frac / 2; c0 = size / 2
    def px(x, y):
        dx, dy = x + 0.5 - c0, y + 0.5 - c0
        d = math.hypot(dx, dy)
        cov = min(1.0, max(0.0, R - d + 0.5))  # сглаживание края
        if mono:
            return (255, 255, 255, int(255 * cov))
        if cov == 0:
            return (*bg, 255) if bg else (0, 0, 0, 0)
        oc = orb_color((dx + R) / (2 * R), (dy + R) / (2 * R))
        if bg:
            return tuple(int(oc[i] * cov + bg[i] * (1 - cov)) for i in range(3)) + (255,)
        return tuple(int(v) for v in oc) + (int(255 * cov),)
    return px

out = sys.argv[1]
png(f'{out}/icon.png', 1024, 1024, make(1024, 0.62, BG), rgb=True)  # App Store: без альфа-канала
png(f'{out}/splash-icon.png', 512, 512, make(512, 0.9, None))
png(f'{out}/android-icon-foreground.png', 512, 512, make(512, 0.5, None))
png(f'{out}/android-icon-background.png', 512, 512, lambda x, y: (*BG, 255))
png(f'{out}/android-icon-monochrome.png', 512, 512, make(512, 0.5, None, mono=True))
