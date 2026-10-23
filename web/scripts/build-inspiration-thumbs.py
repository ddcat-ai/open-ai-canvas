"""为新增灵感来源生成本地缩略图并改写目录 JSON。

Windows 本地 Bun 没有 Bun.Image（导入脚本里的缩略图步骤会跳过），
所以新增来源先用本脚本补缩略图；上游同步时先跑 import-inspirations.mjs，
再跑本脚本即可。每条来源按等距抽样 120 条，和脚本默认值一致。
"""

from __future__ import annotations

import argparse
import io
import json
import re
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.request import Request, urlopen

from PIL import Image

WEB_DIR = Path(__file__).resolve().parent.parent
PUBLIC = WEB_DIR / "public" / "inspirations"
THUMB_ROOT = WEB_DIR / "public" / "inspiration-thumbs"
SOURCES = ("banana-quicker", "gpt-image2-freestyle", "gpt-image2-david")
THUMB_WIDTH = 560
THUMB_QUALITY = 72
MIN_BYTES = 4000
UA = "Mozilla/5.0 (compatible; yingce-inspiration-import/1.0; +https://github.com/ddcat-ai/open-ai-canvas)"


def stride_sample(items: list[dict], count: int) -> list[dict]:
    if len(items) <= count:
        return list(items)
    if count == 1:
        return [items[0]]
    picked, seen = [], set()
    for index in range(count):
        at = round(index * (len(items) - 1) / (count - 1))
        if at in seen:
            continue
        seen.add(at)
        picked.append(items[at])
    return picked


def slug(value: str) -> str:
    cleaned = re.sub(r"[^a-zA-Z0-9_-]+", "-", value.replace(":", "-")).strip("-")
    return cleaned or "item"


def fetch_image(url: str) -> bytes:
    request = Request(url, headers={"User-Agent": UA, "Referer": url.split("/")[0] + "//" + url.split("/")[2]})
    with urlopen(request, timeout=60) as response:
        return response.read()


def build_thumb(source: str, entry: dict, force: bool) -> tuple[str, bool]:
    target = THUMB_ROOT / source / f"{slug(str(entry.get('id', '')))}.webp"
    relative = f"/inspiration-thumbs/{source}/{target.name}"
    if target.exists() and not force:
        if target.stat().st_size >= MIN_BYTES:
            return relative, False
        target.unlink()
    data = fetch_image(str(entry["image"]))
    image = Image.open(io.BytesIO(data)).convert("RGB")
    width, height = image.size
    if width > THUMB_WIDTH:
        image = image.resize((THUMB_WIDTH, round(height * THUMB_WIDTH / width)), Image.LANCZOS)
    buffer = io.BytesIO()
    image.save(buffer, format="WEBP", quality=THUMB_QUALITY, method=6)
    payload = buffer.getvalue()
    if len(payload) < MIN_BYTES:
        raise ValueError(f"缩略图像纯色/白板，跳过：{entry.get('id')}")
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(payload)
    return relative, True


def process(source: str, limit: int, force: bool) -> None:
    path = PUBLIC / f"{source}.json"
    payload = json.loads(path.read_text(encoding="utf-8"))
    entries = payload.get("entries") or []
    selected = stride_sample(entries, limit)
    def work(entry: dict) -> tuple[dict, str | None]:
        try:
            relative, _ = build_thumb(source, entry, force)
            return entry, relative
        except Exception as error:  # noqa: BLE001 - 单条失败不影响整批
            print(f"  ! {source} {entry.get('id')}: {error}")
            return entry, None

    updated = 0
    with ThreadPoolExecutor(max_workers=8) as pool:
        for entry, relative in pool.map(work, selected):
            if relative:
                entry["image"] = relative
                updated += 1

    path.write_text(json.dumps(payload, ensure_ascii=False), encoding="utf-8")
    print(f"{source}: {updated}/{len(selected)} 张缩略图，共 {len(entries)} 条")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--only", choices=SOURCES)
    parser.add_argument("--thumbs", type=int, default=120)
    parser.add_argument("--force", action="store_true")
    args = parser.parse_args()
    for source in (args.only,) if args.only else SOURCES:
        process(source, args.thumbs, args.force)


if __name__ == "__main__":
    main()
