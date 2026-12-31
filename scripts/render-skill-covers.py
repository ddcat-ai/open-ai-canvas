"""Render the curated skill illustrations with Chrome/Chromium and libwebp's cwebp."""

import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path
from xml.etree import ElementTree


ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "assets/skill-cover-art.svg"
MAPPING = ROOT / "backend/builtin/curated/covers.json"
OUTPUT = ROOT / "web/public/skill-covers"
SVG = "{http://www.w3.org/2000/svg}"


def render():
    chrome = os.environ.get("CHROME_BIN") or shutil.which("google-chrome") or shutil.which("chromium")
    if not chrome:
        chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    if not shutil.which(chrome) or not shutil.which("cwebp"):
        raise SystemExit("请安装 Chrome/Chromium 与 cwebp，可通过 CHROME_BIN 指定浏览器路径。")

    sheet = ElementTree.parse(SOURCE).getroot()
    boards = sheet.findall(f"{SVG}svg")
    mapped = set(json.loads(MAPPING.read_text(encoding="utf-8")).values())
    names = {f"/skill-covers/{board.attrib['id']}.webp" for board in boards}
    if names != {path for path in mapped if path.startswith("/skill-covers/")}:
        raise SystemExit("工作样张的画板 ID 与 covers.json 中的文件名不一致。")
    for image in sheet.iter(f"{SVG}image"):
        source_image = SOURCE.parent / image.attrib["href"]
        if not source_image.is_file():
            raise SystemExit(f"找不到画板引用的本地图片 {source_image}")

    OUTPUT.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as temp:
        staging = Path(temp)
        raster = staging / "sheet.png"
        subprocess.run([
            chrome, "--headless", "--disable-gpu", "--disable-component-update", "--no-first-run",
            "--allow-file-access-from-files", "--hide-scrollbars", "--force-device-scale-factor=1",
            f"--user-data-dir={staging / 'profile'}", f"--screenshot={raster}",
            f"--window-size={sheet.attrib['width']},{sheet.attrib['height']}", SOURCE.as_uri(),
        ], check=True)
        for board in boards:
            attrs = board.attrib
            subprocess.run([
                "cwebp", "-quiet", "-m", "6", "-q", "78", "-crop", "0", attrs["y"],
                attrs["width"], attrs["height"], str(raster), "-o", str(staging / f"{attrs['id']}.webp"),
            ], check=True)
        total = 0
        for cover in sorted(staging.glob("*.webp")):
            total += cover.stat().st_size
            shutil.copyfile(cover, OUTPUT / cover.name)
    print(f"已导出 {len(boards)} 张技能样张，共 {total:,} 字节。")


if __name__ == "__main__":
    render()
