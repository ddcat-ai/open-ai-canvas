"""Local OCR and explicit text-slot rendering for reference detail images.

No prompts, network fetches, or model-generated coordinates are executed here.
The calling application owns source-image authorization and approved copy.
"""
from __future__ import annotations

import io
import math
from pathlib import Path

import cv2
import numpy as np
from PIL import Image, ImageDraw, ImageFont, ImageOps

MAX_PIXELS = 20_000_000
MAX_BYTES = 32 << 20
MAX_REGIONS = 200


def decode(data: bytes) -> Image.Image:
    if not data or len(data) > MAX_BYTES:
        raise ValueError("image size exceeds limit")
    try:
        with Image.open(io.BytesIO(data)) as source:
            if source.width * source.height > MAX_PIXELS:
                raise ValueError("image pixels exceed limit")
            source.load()
            upright = ImageOps.exif_transpose(source)
            return upright.convert("RGB")
    except (OSError, Image.DecompressionBombError) as error:
        raise ValueError("invalid image") from error


def analyze(source: Image.Image, engine) -> list[dict]:
    result, _ = engine(cv2.cvtColor(np.asarray(source), cv2.COLOR_RGB2BGR))
    result = result or []
    if len(result) > MAX_REGIONS:
        raise ValueError("too many text regions")
    regions = []
    for polygon, text, score in result:
        if not math.isfinite(float(score)) or not 0 <= score <= 1:
            raise ValueError("invalid OCR confidence")
        points = np.asarray(polygon, dtype=float)
        if points.shape != (4, 2) or not np.isfinite(points).all():
            raise ValueError("invalid OCR polygon")
        points[:, 0] = np.clip(points[:, 0], 0, source.width - 1)
        points[:, 1] = np.clip(points[:, 1], 0, source.height - 1)
        regions.append({"id": f"text-{len(regions)+1}", "sourceText": str(text),
                        "confidence": float(score), "polygon": points.tolist()})
    return regions


def analyze_generated(source: Image.Image, engine) -> list[dict]:
    """Read dense 4K copy in overlapping windows instead of shrinking a whole
    long screen to the detector's small input. Coordinates stay image-relative.
    """
    regions = analyze(source, engine)
    factor = min(1.0, 1024 / source.width)
    readable = source.resize((round(source.width*factor), round(source.height*factor)))
    if readable.height <= 1152:
        return regions
    for top in range(0, readable.height, 960):
        crop = readable.crop((0, top, readable.width, min(top+1152, readable.height)))
        if crop.height < 96:
            break
        for region in analyze(crop, engine):
            points = (np.asarray(region['polygon']) + [0, top]) / factor
            points[:, 0] = np.clip(points[:, 0], 0, source.width-1)
            points[:, 1] = np.clip(points[:, 1], 0, source.height-1)
            region = dict(region, polygon=points.tolist(), id=f'actual-{len(regions)+1}')
            regions.append(region)
    if len(regions) > MAX_REGIONS:
        raise ValueError('too many generated text regions')
    return regions


def polygon_mask(size: tuple[int, int], region: dict) -> np.ndarray:
    points = np.asarray(region["polygon"], dtype=float)
    width, height = size
    if (points.shape != (4, 2) or not np.isfinite(points).all()
            or (points < 0).any() or (points[:, 0] >= width).any()
            or (points[:, 1] >= height).any()):
        raise ValueError("text polygon outside source")
    mask = np.zeros((height, width), dtype=np.uint8)
    cv2.fillPoly(mask, [points.astype(np.int32)], 255)
    return mask


def remove_text(source: Image.Image, regions: list[dict], *, preserve_ornaments: bool = True) -> tuple[Image.Image, list[dict]]:
    pixels = np.asarray(source).copy()
    if not preserve_ornaments:
        # Window OCR can see the same line more than once. Erase their union in
        # one pass; repeated erasure invents flat patches and loses foreground.
        mask = np.zeros((source.height, source.width), dtype=np.uint8)
        for region in regions:
            mask = cv2.bitwise_or(mask, polygon_mask(source.size, region))
        mask = cv2.dilate(mask, np.ones((3, 3), dtype=np.uint8))
        return Image.fromarray(cv2.inpaint(pixels, mask, 3, cv2.INPAINT_TELEA)), []
    styles = []
    for region in regions:
        points = np.asarray(region["polygon"], dtype=float)
        if (points.shape != (4, 2) or not np.isfinite(points).all()
                or (points < 0).any() or (points[:, 0] >= source.width).any()
                or (points[:, 1] >= source.height).any()):
            raise ValueError("text polygon outside source")
        left, top = np.maximum(0, np.floor(points.min(axis=0)).astype(int) - 7)
        right, bottom = np.minimum(source.size, np.ceil(points.max(axis=0)).astype(int) + 8)
        local = pixels[top:bottom, left:right].copy()
        mask = polygon_mask((right-left, bottom-top), {"polygon": (points-[left, top]).tolist()})
        outer = cv2.dilate(mask, np.ones((11, 11), dtype=np.uint8))
        inner = cv2.dilate(mask, np.ones((3, 3), dtype=np.uint8))
        ring = (outer > 0) & (inner == 0)
        if ring.sum() < 12:
            raise ValueError("text region has insufficient surrounding pixels")
        border = local[ring].astype(float)
        background = np.median(border, axis=0)
        selected = local[mask > 0].astype(float)
        contrast = np.linalg.norm(selected - background, axis=1)
        candidates = selected[contrast >= max(45, float(np.quantile(contrast, .6)))]
        if len(candidates) < 3:
            raise ValueError("text foreground cannot be separated")
        bins, counts = np.unique((candidates // 32).astype(int), axis=0, return_counts=True)
        dominant = bins[counts.argmax()]
        cluster = candidates[np.all((candidates // 32).astype(int) == dominant, axis=1)]
        foreground = np.median(cluster, axis=0)
        difference = local.astype(float) - background
        direction = foreground - background
        projection = (difference @ direction) / max(1, float(direction @ direction))
        residual = np.linalg.norm(difference - projection[..., None]*direction, axis=2)
        # Antialiasing and light outlines lie on the foreground/background color
        # axis. A differently colored ornament, such as an orange underline, does not.
        # Only chromatic accents qualify as ornaments. Water, shadows and white
        # outlines are not decoration to paste back over replacement lettering.
        saturation = local.max(axis=2).astype(float) - local.min(axis=2)
        ornament = ((outer > 0) & (residual > 45) & (saturation > 75)
                    & (np.linalg.norm(difference, axis=2) > 60)) if preserve_ornaments else np.zeros(mask.shape, dtype=bool)
        # Erase glyphs, not the entire OCR rectangle: a solid rectangular fill
        # produces visible patches on gradients and photographic backgrounds.
        glyph = ((mask > 0) & (np.linalg.norm(difference, axis=2) > 35)
                 & ((residual < 60) | (saturation < 45)))
        ink = cv2.dilate(glyph.astype(np.uint8)*255, np.ones((3, 3), dtype=np.uint8))
        if not preserve_ornaments:
            ink = cv2.dilate(mask, np.ones((3, 3), dtype=np.uint8))
        ink[ornament] = 0
        flat = float(np.quantile(np.linalg.norm(border-background, axis=1), .7)) < 18
        if flat and preserve_ornaments:
            local[ink > 0] = np.clip(background, 0, 255).astype(np.uint8)
        else:
            local = cv2.inpaint(local, ink, 3, cv2.INPAINT_TELEA)
        pixels[top:bottom, left:right] = local
        styles.append({"color": tuple(int(v) for v in foreground), "flatBackground": flat,
                       "ornament": ornament, "bounds": (left, top, right, bottom)})
    return Image.fromarray(pixels), styles


def validate_copy(regions: list[dict], replacements: list[dict], font_path: str) -> dict[str, str]:
    if len(regions) > MAX_REGIONS or len(replacements) != len(regions):
        raise ValueError("every source text slot needs exactly one replacement")
    ids = [region["id"] for region in regions]
    texts = {item["id"]: item["text"] for item in replacements}
    if len(texts) != len(replacements) or set(texts) != set(ids) or len(set(ids)) != len(ids):
        raise ValueError("text slots are missing, duplicated, or unknown")
    if any(not isinstance(text, str) or len(text) > 160 or "\n" in text for text in texts.values()):
        raise ValueError("invalid replacement text")
    if not Path(font_path).is_file():
        raise ValueError("configured font unavailable")
    return texts


def compose(source: Image.Image, regions: list[dict], replacements: list[dict], font_path: str) -> Image.Image:
    texts = validate_copy(regions, replacements, font_path)
    clean, styles = remove_text(source, regions)
    scaffold = layout_scaffold(source, clean, regions, replacements, styles)
    return render_text(scaffold, source, regions, texts, styles, font_path)


def fitted_text(points, text: str, font_path: str):
    width = float(np.linalg.norm(points[1]-points[0]))
    height = float(np.linalg.norm(points[3]-points[0]))
    if width < 3 or height < 3:
        raise ValueError("text slot too small")
    # OCR boxes include ascender/outline padding and can overlap adjacent lines.
    # Retain a vertical inset rather than filling that padded height with glyphs.
    size = max(1, round(height * 1.4))
    while size > 1:
        font = ImageFont.truetype(font_path, size)
        bbox = font.getbbox(text)
        if bbox[2]-bbox[0] <= width and bbox[3]-bbox[1] <= height * .80:
            break
        size -= 1
    if size < height * .45:
        raise ValueError("replacement is too long for source text slot")
    return width, height, font, bbox


def validate_fit(regions: list[dict], replacements: list[dict], font_path: str) -> list[str]:
    texts = validate_copy(regions, replacements, font_path)
    issues = []
    for region in regions:
        if not texts[region["id"]]:
            continue
        points = np.asarray(region["polygon"], dtype=float)
        if points.shape != (4, 2) or not np.isfinite(points).all():
            raise ValueError("invalid polygon")
        try:
            fitted_text(points, texts[region["id"]], font_path)
        except ValueError:
            issues.append(region["id"])
    return issues


def render_text(clean: Image.Image, source: Image.Image, regions: list[dict], texts: dict[str, str], styles: list[dict], font_path: str) -> Image.Image:
    for region, style in zip(regions, styles, strict=True):
        text = texts[region["id"]]
        if not text:
            continue
        points = np.asarray(region["polygon"])
        width, height, font, bbox = fitted_text(points, text, font_path)
        layer = Image.new("RGBA", (max(1, round(width)), max(1, round(height))))
        left, top = np.floor(points.min(axis=0)).astype(int)
        right, bottom = np.ceil(points.max(axis=0)).astype(int)
        background = np.median(np.asarray(clean)[top:bottom, left:right].reshape(-1, 3), axis=0)
        color = style['color']
        luminance = np.array([.2126, .7152, .0722])
        if abs(np.dot(color, luminance)-np.dot(background, luminance)) < 70:
            color = (55, 55, 55) if np.dot(background, luminance) > 140 else (245, 245, 245)
        ImageDraw.Draw(layer).text((-bbox[0], (height-(bbox[3]-bbox[1]))/2-bbox[1]), text, font=font, fill=(*color, 255))
        corners = np.float32([[0, 0], [layer.width-1, 0], [layer.width-1, layer.height-1], [0, layer.height-1]])
        transform = cv2.getPerspectiveTransform(corners, points.astype(np.float32))
        warped = cv2.warpPerspective(np.asarray(layer), transform, source.size)
        clean = Image.alpha_composite(clean.convert("RGBA"), Image.fromarray(warped)).convert("RGB")
        left, top, right, bottom = style["bounds"]
        composite = np.asarray(clean).copy()
        original = np.asarray(source)[top:bottom, left:right]
        composite[top:bottom, left:right][style["ornament"]] = original[style["ornament"]]
        clean = Image.fromarray(composite)
    return clean


def card_geometry(source: Image.Image, *, generated: bool = False, minimum: int = 3):
    """Detect separated large rounded cards, never infer product silhouettes.

    Small text bridges are opened before finding components. Ambiguous layouts
    remain untouched; this is not a general semantic segmentation model.
    """
    width = min(658, source.width)
    scale = width/source.width
    small = source.resize((width, round(source.height*scale)))
    pixels = np.asarray(small)
    border = np.concatenate([pixels[:3].reshape(-1, 3), pixels[-3:].reshape(-1, 3),
                             pixels[:, :3].reshape(-1, 3), pixels[:, -3:].reshape(-1, 3)])
    background = np.median(border, axis=0)
    if np.quantile(np.linalg.norm(border-background, axis=1), .70) > 15:
        return [], background
    mask = (np.linalg.norm(pixels.astype(float)-background, axis=2) > 16).astype(np.uint8)*255
    mask = cv2.morphologyEx(mask, cv2.MORPH_OPEN, np.ones((15, 15), np.uint8))
    mask = cv2.morphologyEx(mask, cv2.MORPH_CLOSE, np.ones((9, 9), np.uint8))
    contours, _ = cv2.findContours(mask, cv2.RETR_EXTERNAL, cv2.CHAIN_APPROX_SIMPLE)
    cards = []
    for contour in contours:
        x, y, w, h = cv2.boundingRect(contour)
        area = cv2.contourArea(contour)
        if w < width*.2 or h < small.height*.08 or area < width*small.height*.04:
            continue
        if area/(w*h) < (.68 if generated else .88):
            return [], background
        cards.append({'box': np.array([x, y, x+w, y+h])/scale, 'contour': contour/scale})
    if not minimum <= len(cards) <= 12:
        return [], background
    # Match columns and their vertical sequence, preserving masonry staggering.
    cards.sort(key=lambda card: (0 if (card['box'][2]-card['box'][0])/source.width > .75 else 1,
                                round((card['box'][0]+card['box'][2])/2/source.width*4), card['box'][1]))
    return cards, background


def layout_scaffold(source: Image.Image, clean: Image.Image, regions: list[dict],
                    replacements: list[dict], styles: list[dict]) -> Image.Image:
    """Keep layout geometry without feeding another product's silhouette or
    exploded parts back to the image model as a shape-conditioning reference.
    """
    cards, border = card_geometry(source, minimum=1)
    result = Image.new('RGB', source.size, tuple(int(v) for v in border))
    draw = ImageDraw.Draw(result)
    pixels = np.asarray(clean)
    for card in cards:
        left, top, right, bottom = np.round(card['box']).astype(int)
        sample = pixels[top:bottom, left:right].reshape(-1, 3)
        brightness = sample @ np.array([.2126, .7152, .0722])
        # Use the light background population, not a dark product silhouette.
        sample = sample[(brightness >= np.quantile(brightness, .65)) &
                        (brightness <= np.quantile(brightness, .90))]
        color = tuple(int(v) for v in np.median(sample, axis=0)) if len(sample) else tuple(int(v) for v in border)
        draw.rounded_rectangle((left, top, right-1, bottom-1), radius=min(right-left, bottom-top)*.07, fill=color)
    roles = {item['id']: item.get('role', 'copy') for item in replacements}
    for region, style in zip(regions, styles, strict=True):
        if roles[region['id']] == 'product-mark' or not style['flatBackground']:
            continue
        # Preserve nearby flat label borders and rules. Photographic backdrops
        # never get copied, so reference products cannot leak through the slots.
        bounds = style['bounds']
        patch = clean.crop(bounds)
        values = np.asarray(patch).reshape(-1, 3)
        median = np.median(values, axis=0)
        if np.quantile(np.linalg.norm(values-median, axis=1), .9) < 25:
            continue
        # Only sparse neutral graphic lines, not filled shapes or photographs.
        ink = (values.max(axis=1)-values.min(axis=1) < 15) & (np.linalg.norm(values-median, axis=1) > 70)
        if 0 < ink.mean() < .15:
            mask = Image.fromarray((ink.reshape(patch.height, patch.width)*255).astype(np.uint8))
            result.paste(patch, bounds[:2], mask)
    return result


def photo_rectangle(box, regions, replacements):
    """Largest rectangular photograph area that does not intersect copy slots."""
    texts = {item['id']: item['text'] for item in replacements}
    left, top, right, bottom = box
    margin = max(4, (right-left)*.018)
    blocks = []
    for region in regions:
        if not texts.get(region['id']):
            continue
        points = np.asarray(region['polygon'])
        x1, y1 = points.min(axis=0)-margin
        x2, y2 = points.max(axis=0)+margin
        if x1 < right and x2 > left and y1 < bottom and y2 > top:
            blocks.append((max(left, x1), max(top, y1), min(right, x2), min(bottom, y2)))
    xs = sorted({left, right, *(x for block in blocks for x in (block[0], block[2]))})
    best, area = tuple(box), 0
    for a, x1 in enumerate(xs[:-1]):
        for x2 in xs[a+1:]:
            if x2-x1 < (right-left)*.15:
                continue
            occupied = sorted((b[1], b[3]) for b in blocks if b[0] < x2 and b[2] > x1)
            start = top
            for y1, y2 in occupied+[(bottom, bottom)]:
                if (x2-x1)*(y1-start) > area:
                    best, area = (x1, start, x2, y1), (x2-x1)*(y1-start)
                start = max(start, y2)
    return best


def restore_cards(source: Image.Image, generated: Image.Image, clean: Image.Image,
                  regions=(), replacements=(), *, detail_photo_grid=False) -> Image.Image:
    minimum = 1 if detail_photo_grid else 3
    target, background = card_geometry(source, minimum=minimum)
    actual, _ = card_geometry(generated, generated=True, minimum=minimum)
    if detail_photo_grid and len(target) == 1:
        # Several independently framed close-ups belong inside the source's one
        # photographic region. Preserve the collage as a group below the title.
        actual = [{'box': np.array([0, 0, generated.width, generated.height])}]
    if not target or len(target) != len(actual):
        return clean
    for left, right in zip(target, actual, strict=True):
        # Do not map a full-width panel to a column or rearrange column identity.
        a, b = left['box']/[source.width, source.height, source.width, source.height], right['box']/[generated.width, generated.height, generated.width, generated.height]
        if abs((a[0]+a[2]-b[0]-b[2])/2) > .12 or abs((a[2]-a[0])-(b[2]-b[0])) > .15:
            return clean
    result = Image.new('RGB', generated.size, tuple(int(v) for v in background))
    scale = np.array(generated.size)/np.array(source.size)
    for left, right in zip(target, actual, strict=True):
        dest = np.round(left['box']*np.tile(scale, 2)).astype(int)
        crop = clean.crop(tuple(np.round(right['box']).astype(int)))
        size = (dest[2]-dest[0], dest[3]-dest[1])
        pixels = np.asarray(crop)
        border = np.concatenate((pixels[:3].reshape(-1, 3), pixels[-3:].reshape(-1, 3),
                                 pixels[:, :3].reshape(-1, 3), pixels[:, -3:].reshape(-1, 3)))
        fitted = Image.new('RGB', size, tuple(int(v) for v in np.median(border, axis=0)))
        slot = np.round(np.array(photo_rectangle(left['box'], regions, replacements))*np.tile(scale, 2)).astype(int)
        slot_w, slot_h = max(1, slot[2]-slot[0]), max(1, slot[3]-slot[1])
        # Avoid severely crushing/shrinking a product if the generated card does
        # not match the remaining text-free sub-rectangle cleanly.
        if crop.width > 0 and crop.height > 0 and min(slot_w/crop.width, slot_h/crop.height) < .50:
            return clean
        photo = ImageOps.contain(crop, (slot_w, slot_h), method=Image.Resampling.LANCZOS)
        fitted.paste(photo, ((slot[0]+slot[2]-photo.width)//2-dest[0],
                             (slot[1]+slot[3]-photo.height)//2-dest[1]))
        mask = Image.new('L', size)
        ImageDraw.Draw(mask).rounded_rectangle((0, 0, size[0]-1, size[1]-1),
                                              radius=min(size)*.07, fill=255)
        result.paste(fitted, (dest[0], dest[1]), mask)
    return result


def remove_unbacked_rules(image: Image.Image, regions, replacements) -> Image.Image:
    """Remove isolated neutral rules crossing copy and unlabelled dimension bars.

    Work on connected ink, never on a product-sized bounding rectangle. A
    dimension bar needs a straight spine and perpendicular caps at both ends.
    """
    measurements = [item for item in replacements if item.get('role') == 'measurement']
    no_dimensions = bool(measurements) and not any(item['text'] for item in measurements)
    texts = {item['id']: item['text'] for item in replacements}
    slots = np.zeros((image.height, image.width), dtype=np.uint8)
    for region in regions:
        if texts.get(region['id']):
            slots |= polygon_mask(image.size, region)
    pixels = np.asarray(image)
    ink = ((pixels.max(2).astype(float)-pixels.min(2) < 24) & (pixels.mean(2) < 155)).astype(np.uint8)
    _, labels, stats, _ = cv2.connectedComponentsWithStats(ink)
    mask = np.zeros(ink.shape, dtype=np.uint8)
    for label, (x, y, width, height, area) in enumerate(stats[1:], 1):
        horizontal = width > image.width*.12 and width > height*8
        vertical = height > image.height*.12 and height > width*8
        if not (horizontal or vertical):
            continue
        component = labels[y:y+height, x:x+width] == label
        aligned = component if horizontal else component.T
        short, long = aligned.shape
        if aligned.sum(axis=1).max() < long*.85:
            continue
        end = max(1, round(long*.05))
        capped = (short >= 5 and area/(width*height) < .2
                  and aligned[:, :end].sum(axis=0).max() >= short*.65
                  and aligned[:, -end:].sum(axis=0).max() >= short*.65)
        crosses_copy = short <= max(3, min(image.size)*.003) and np.any(component & (slots[y:y+height, x:x+width] > 0))
        if crosses_copy or (no_dimensions and capped):
            mask[y:y+height, x:x+width][component] = 255
    if not mask.any():
        return image
    # Generated rules can have a light outline beyond their dark OCR-like core.
    padding = max(3, round(min(image.size)*.005) | 1)
    mask = cv2.dilate(mask, np.ones((padding, padding), dtype=np.uint8))
    return Image.fromarray(cv2.inpaint(pixels, mask, max(3, padding), cv2.INPAINT_TELEA))


def finalize(source: Image.Image, generated: Image.Image, regions: list[dict], replacements: list[dict],
             actual_regions: list[dict], product_texts: list[str], font_path: str, *, detail_photo_grid=False) -> Image.Image:
    """Erase detected generated copy, then draw the approved source text layer.

    Own product marks can survive outside copy slots. OCR misses and product
    geometry are not certified by this operation and need separate acceptance.
    """
    if abs((generated.width/generated.height)/(source.width/source.height)-1) > .02:
        raise ValueError("generated aspect ratio differs from source screen")
    texts = validate_copy(regions, replacements, font_path)
    scale = np.array(generated.size, dtype=float) / np.array(source.size)
    scaled = [dict(region, polygon=(np.asarray(region["polygon"])*scale).tolist()) for region in regions]
    normalize = lambda value: ''.join(ch.lower() for ch in value if ch.isalnum())
    known = {normalize(text) for text in product_texts if normalize(text)}
    copy_tokens = {normalize(text) for text in texts.values()}
    copy_tokens.update(normalize(region.get('sourceText', '')) for region in regions)
    remove = []
    for actual in actual_regions:
        token = normalize(actual['sourceText'])
        # Loops, straps and round buttons are frequently recognized as D/O/a.
        # A lone Latin glyph is not sufficient evidence for destructive erasure;
        # only explicit source/approved copy can establish it as page lettering.
        if len(token) == 1 and token.isascii() and token.isalpha() and token not in copy_tokens:
            continue
        points = np.asarray(actual["polygon"], dtype=float)
        center = points.mean(axis=0)
        in_copy_slot = any(texts[region["id"]] and cv2.pointPolygonTest(
            np.asarray(region["polygon"], dtype=np.float32), tuple(center), False) >= 0 for region in scaled)
        if not in_copy_slot:
            is_known_mark = token in known or (
                len(token) >= 2 and any(len(k) >= 2 and (token in k or k in token) for k in known)
            )
            if is_known_mark:
                continue
            confidence = float(actual.get("confidence", 1.0))
            if confidence < 0.72 and token not in copy_tokens:
                continue
        remove.append(actual)
    clean, _ = remove_text(generated, remove, preserve_ornaments=False)
    clean = restore_cards(source, generated, clean, regions, replacements, detail_photo_grid=detail_photo_grid)
    clean = remove_unbacked_rules(clean, scaled, replacements)
    # Source geometry, font colors and ornaments are authoritative; generated
    # lettering is never used to decide spelling or final text positions.
    resized = source.resize(generated.size, Image.Resampling.LANCZOS)
    _, styles = remove_text(resized, scaled)
    return render_text(clean, resized, scaled, texts, styles, font_path)


def encode(source: Image.Image) -> bytes:
    output = io.BytesIO()
    source.save(output, format="PNG")
    return output.getvalue()
