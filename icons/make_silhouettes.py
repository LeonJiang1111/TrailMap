#!/usr/bin/env python3
"""为 TrailMap 点位图标生成「剪影 + 字形遮罩」素材（SDF 解码）。

源图标（SDF/*.png）是真 SDF：alpha = 距离场（128≈图形真实边缘），
字形是水滴内部的「半透明谷」，运行时直接当普通位图着色就会中间透明。

本脚本把 SDF 解码成两张辅助位图：
- sil/<name>.png   水滴剪影（含字形区域，边缘在 alpha=128 处裁齐）：
  运行时 destination-in 裁剪，把垫白限制在水滴范围内。
- glyph/<name>.png 字形遮罩（白色，谷心纯白、边缘 1px 过渡）：
  运行时 source-over 把字形刷成纯白色。

最终运行时合成：SDF 原图整体着色 → destination-over 垫白 →
destination-in 剪影 → source-over 字形遮罩 = 彩色水滴 + 纯白字形。

用法：python3 icons/make_silhouettes.py
输出：icons/SDF/{sil,glyph}/ 与 src/frontend/icons/{sil,glyph}/
"""
import os
import sys
from collections import deque

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(ROOT, "icons", "SDF")
OUT_DIRS = {
    "sil": [os.path.join(ROOT, "icons", "SDF", "sil"),
            os.path.join(ROOT, "src", "frontend", "icons", "sil")],
    "glyph": [os.path.join(ROOT, "icons", "SDF", "glyph"),
              os.path.join(ROOT, "src", "frontend", "icons", "glyph")],
}

EDGE = 128      # SDF 边缘阈值：alpha > EDGE 为图形内部
CORE = 100      # 谷心阈值：alpha <= CORE 的字形区域遮罩纯白


def decode(img: Image.Image):
    """返回 (silhouette, glyph_mask, glyph_px)。两者均为 RGBA。"""
    img = img.convert("RGBA")
    w, h = img.size
    alpha = img.split()[3].load()
    # 从四周边界出发，沿 alpha <= EDGE 泛洪：走到的是「图标外部 + 外缘过渡带」
    outside = bytearray(w * h)
    q = deque()
    for x in range(w):
        q.append((x, 0))
        q.append((x, h - 1))
    for y in range(h):
        q.append((0, y))
        q.append((w - 1, y))
    while q:
        x, y = q.popleft()
        if not (0 <= x < w and 0 <= y < h):
            continue
        i = y * w + x
        if outside[i] or alpha[x, y] > EDGE:
            continue
        outside[i] = 1
        q.extend(((x - 1, y), (x + 1, y), (x, y - 1), (x, y + 1)))

    sil = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    mask = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    sp, mp = sil.load(), mask.load()
    glyph_px = 0
    for y in range(h):
        for x in range(w):
            i = y * w + x
            if outside[i]:
                continue
            a = alpha[x, y]
            sp[x, y] = (255, 255, 255, 255)
            if a <= CORE:
                mp[x, y] = (255, 255, 255, 255)
                glyph_px += 1
            elif a <= EDGE:
                # 谷边缘 1px 过渡带：按比例给遮罩透明度
                mp[x, y] = (255, 255, 255, round((EDGE - a) * 255 / (EDGE - CORE)))
    return sil, mask, glyph_px


def main() -> int:
    names = sorted(n for n in os.listdir(SRC) if n.endswith(".png"))
    if not names:
        print("未找到源图标", file=sys.stderr)
        return 1
    for dirs in OUT_DIRS.values():
        for d in dirs:
            os.makedirs(d, exist_ok=True)
    for name in names:
        img = Image.open(os.path.join(SRC, name))
        sil, mask, glyph_px = decode(img)
        for d in OUT_DIRS["sil"]:
            sil.save(os.path.join(d, name))
        for d in OUT_DIRS["glyph"]:
            mask.save(os.path.join(d, name))
        print(f"{name}: 字形 {glyph_px} px")
    print(f"完成：{len(names)} 组剪影+遮罩 → icons/SDF/{{sil,glyph}} 与 src/frontend/icons/{{sil,glyph}}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
