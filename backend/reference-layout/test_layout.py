import unittest
from unittest.mock import patch

import numpy as np
from PIL import Image, ImageDraw

from layout import decode, encode, remove_text, polygon_mask, compose, finalize, analyze_generated, card_geometry, restore_cards, layout_scaffold, photo_rectangle, remove_unbacked_rules


class LayoutTests(unittest.TestCase):
    def test_dimension_caps_require_confirmed_values_and_preserve_product_edges(self):
        image = Image.new('RGB', (400, 800), (230, 230, 230))
        draw = ImageDraw.Draw(image)
        draw.line((30, 300, 30, 700), fill=(245, 245, 245), width=4)
        for y in (300, 700):
            draw.line((22, y, 38, y), fill=(245, 245, 245), width=4)
        draw.line((30, 300, 30, 700), fill=(80, 80, 80), width=2)
        for y in (300, 700):
            draw.line((22, y, 38, y), fill=(80, 80, 80), width=2)
        draw.arc((100, 300, 300, 700), 0, 180, fill=(80, 80, 80), width=3)
        replacement = [{'id': 'dimension', 'role': 'measurement', 'text': ''}]
        result = remove_unbacked_rules(image, [], replacement)
        self.assertGreater(min(result.getpixel((30, 500))), 210)
        self.assertLess(np.asarray(result)[295:706, 18:43].max(), 240)
        self.assertTrue(np.array_equal(np.asarray(image)[:, 90:], np.asarray(result)[:, 90:]))
        replacement[0]['text'] = '12cm'
        self.assertIs(remove_unbacked_rules(image, [], replacement), image)

    def test_rules_crossing_copy_are_removed_but_other_rules_remain(self):
        image = Image.new('RGB', (400, 800), (230, 230, 230))
        draw = ImageDraw.Draw(image)
        for y in (200, 300):
            draw.line((30, y, 300, y), fill=(80, 80, 80), width=2)
        regions = [{'id': 'copy', 'polygon': [[50, 180], [200, 180], [200, 220], [50, 220]]}]
        result = remove_unbacked_rules(image, regions, [{'id': 'copy', 'text': 'copy'}])
        self.assertGreater(min(result.getpixel((100, 200))), 210)
        self.assertEqual(result.getpixel((100, 300)), image.getpixel((100, 300)))

    def test_finalization_preserves_shapes_misread_as_latin_letters(self):
        source = Image.new('RGB', (240, 400), (230, 230, 230))
        generated = source.copy()
        draw = ImageDraw.Draw(generated)
        actual = []
        for index, text in enumerate(('D', 'O', 'a', 'SALE')):
            top = 20 + index*90
            draw.ellipse((50, top, 150, top+60), outline=(25, 25, 25), width=12)
            actual.append({'sourceText': text, 'polygon': [[45, top-5], [155, top-5], [155, top+65], [45, top+65]]})
        with patch('layout.validate_copy', return_value={}), patch('layout.render_text', side_effect=lambda clean, *args: clean):
            result = finalize(source, generated, [], [], actual, [], 'unused.ttf')
        self.assertTrue(np.array_equal(np.asarray(generated)[:280], np.asarray(result)[:280]))
        self.assertGreater(min(result.getpixel((100, 290))), 200)

    def test_explicit_single_letter_copy_can_still_be_erased(self):
        source = Image.new('RGB', (160, 160), (230, 230, 230))
        generated = source.copy()
        ImageDraw.Draw(generated).rectangle((40, 40, 60, 65), fill=(20, 20, 20))
        ImageDraw.Draw(source).rectangle((40, 40, 60, 65), fill=(20, 20, 20))
        region = {'id': 'label', 'sourceText': 'D', 'polygon': [[35, 35], [65, 35], [65, 70], [35, 70]]}
        with patch('layout.validate_copy', return_value={'label': 'D'}), patch('layout.render_text', side_effect=lambda clean, *args: clean):
            result = finalize(source, generated, [region], [{'id': 'label', 'text': 'D'}], [region], [], 'unused.ttf')
        self.assertGreater(min(result.getpixel((50, 50))), 210)

    def test_removes_dark_type_and_preserves_orange_ornament(self):
        source = Image.new("RGB", (160, 100), (225, 225, 221))
        draw = ImageDraw.Draw(source)
        draw.rectangle((30, 30, 60, 60), fill=(30, 30, 30))
        draw.line((20, 55, 100, 55), fill=(245, 85, 15), width=4)
        region = {"id": "text-1", "polygon": [[25, 25], [110, 25], [110, 65], [25, 65]]}
        result, _ = remove_text(source, [region])
        self.assertEqual(result.getpixel((40, 40)), (225, 225, 221))
        self.assertEqual(result.getpixel((40, 55)), (245, 85, 15))
        self.assertTrue(np.array_equal(np.asarray(source)[:15], np.asarray(result)[:15]))

    def test_rejects_outside_and_nonfinite_polygons(self):
        for polygon in ([[0, 0], [200, 0], [100, 20], [0, 20]], [[0, 0], [float('nan'), 0], [10, 20], [0, 20]]):
            with self.assertRaises(ValueError):
                polygon_mask((100, 100), {"polygon": polygon})

    def test_cannot_silently_drop_or_duplicate_copy_slots(self):
        source = Image.new("RGB", (100, 100))
        regions = [{"id": "one"}, {"id": "two"}]
        for replacements in ([{"id": "one", "text": "a"}], [{"id": "one", "text": "a"}, {"id": "one", "text": "b"}]):
            with self.assertRaises(ValueError):
                compose(source, regions, replacements, "unused.ttf")

    def test_decode_uses_actual_dimensions(self):
        self.assertEqual(decode(encode(Image.new("RGB", (45, 90)))).size, (45, 90))
        with self.assertRaises(ValueError):
            decode(b'not an image')

    def test_clears_light_outlines_instead_of_preserving_them_as_decoration(self):
        source = Image.new("RGB", (160, 100), (225, 225, 221))
        draw = ImageDraw.Draw(source)
        draw.rectangle((30, 30, 60, 60), fill=(252, 252, 252))
        draw.rectangle((32, 32, 58, 58), fill=(30, 30, 30))
        region = {"id": "text-1", "polygon": [[25, 25], [110, 25], [110, 65], [25, 65]]}
        result, _ = remove_text(source, [region])
        self.assertEqual(result.getpixel((30, 30)), (225, 225, 221))

    def test_finalization_rejects_distorted_provider_canvas(self):
        with self.assertRaisesRegex(ValueError, "aspect ratio"):
            finalize(Image.new("RGB", (100, 200)), Image.new("RGB", (200, 200)), [], [], [], [], "unused.ttf")

    def test_generated_ocr_reads_small_copy_in_overlapping_windows(self):
        sizes = []
        def engine(pixels):
            h, w = pixels.shape[:2]
            sizes.append((w, h))
            return [[[[10, 10], [60, 10], [60, 30], [10, 30]], 'small copy', .99]], None
        regions = analyze_generated(Image.new('RGB', (2000, 4000)), engine)
        self.assertGreater(len(sizes), 2)
        self.assertEqual(sizes[1][0], 1024)
        self.assertTrue(any(r['polygon'][0][1] > 1800 for r in regions))
        for region in regions:
            polygon_mask((2000, 4000), region)

    def test_duplicate_ocr_masks_are_erased_once_without_style_failure(self):
        source = Image.new('RGB', (160, 100), (230, 230, 230))
        ImageDraw.Draw(source).rectangle((40, 30, 60, 55), fill=(20, 20, 20))
        region = {'polygon': [[35, 25], [65, 25], [65, 60], [35, 60]]}
        cleaned, _ = remove_text(source, [region, region], preserve_ornaments=False)
        self.assertGreater(min(cleaned.getpixel((50, 40))), 210)

    def test_restores_masonry_gutters_without_stretching_photos(self):
        source = Image.new('RGB', (600, 1000), (245, 245, 245))
        generated = source.copy()
        target = [(20, 20, 580, 200), (20, 220, 285, 680), (315, 220, 580, 550),
                  (20, 710, 285, 960), (315, 580, 580, 960)]
        actual = [(20, 20, 580, 200), (20, 220, 285, 560), (315, 220, 580, 560),
                  (20, 590, 285, 960), (315, 590, 580, 960)]
        for canvas, boxes in ((source, target), (generated, actual)):
            draw = ImageDraw.Draw(canvas)
            for index, box in enumerate(boxes):
                draw.rounded_rectangle(box, radius=18, fill=(210, 205, 200))
                x, y = (box[0]+box[2])//2, (box[1]+box[3])//2
                draw.ellipse((x-25, y-25, x+25, y+25), fill=(180, 30, 30))
        self.assertEqual(len(card_geometry(source)[0]), 5)
        restored = restore_cards(source, generated, generated)
        self.assertEqual(restored.getpixel((150, 695)), (245, 245, 245))
        self.assertEqual(restored.getpixel((450, 565)), (245, 245, 245))
        red = np.asarray(restored)[220:680, 20:285]
        ys, xs = np.where((red[:,:,0] > 140) & (red[:,:,1] < 80))
        self.assertLess(abs((xs.max()-xs.min())-(ys.max()-ys.min())), 3)

    def test_ambiguous_full_photo_layout_is_untouched(self):
        source = Image.new('RGB', (300, 600), (80, 90, 100))
        actual = Image.new('RGB', source.size, (160, 170, 180))
        self.assertIs(restore_cards(source, actual, actual), actual)

    def test_template_removes_reference_product_and_keeps_card_geometry(self):
        source = Image.new('RGB', (400, 800), (245, 245, 245))
        draw = ImageDraw.Draw(source)
        draw.rounded_rectangle((20, 20, 380, 780), radius=25, fill=(220, 219, 217))
        draw.rectangle((140, 280, 260, 600), fill=(190, 25, 25))
        result = layout_scaffold(source, source, [], [], [])
        self.assertEqual(result.getpixel((200, 400)), (220, 219, 217))
        self.assertEqual(result.getpixel((5, 5)), (245, 245, 245))
        self.assertFalse(np.any((np.asarray(result)[:,:,0] > 150) & (np.asarray(result)[:,:,1] < 80)))

    def test_photo_area_reserves_title_and_side_labels(self):
        regions = [{'id': 'title', 'polygon': [[20, 20], [280, 20], [280, 90], [20, 90]]}]
        replacements = [{'id': 'title', 'text': 'visible title'}]
        box = photo_rectangle((0, 0, 300, 500), regions, replacements)
        self.assertGreater(box[1], 90)
        self.assertEqual(box[2:], (300, 500))
        regions = [{'id': 'label', 'polygon': [[200, 50], [290, 50], [290, 160], [200, 160]]}]
        box = photo_rectangle((0, 0, 300, 200), regions, [{'id': 'label', 'text': 'side label'}])
        self.assertLess(box[2], 200)
        self.assertEqual((box[0], box[1], box[3]), (0, 0, 200))

    def test_detail_collage_cannot_cover_single_card_title(self):
        source = Image.new('RGB', (400, 800), (245, 245, 245))
        ImageDraw.Draw(source).rounded_rectangle((15, 15, 385, 785), radius=25, fill=(220, 220, 220))
        generated = Image.new('RGB', source.size, (245, 245, 245))
        draw = ImageDraw.Draw(generated)
        for top in (20, 280, 540):
            draw.rectangle((20, top, 380, top+230), fill=(190, 25, 25))
        regions = [{'id': 'title', 'polygon': [[40, 50], [300, 50], [300, 210], [40, 210]]}]
        result = restore_cards(source, generated, generated, regions, [{'id': 'title', 'text': 'title'}], detail_photo_grid=True)
        pixels = np.asarray(result)
        self.assertFalse(np.any((pixels[:220,:,0] > 150) & (pixels[:220,:,1] < 80)))
        self.assertTrue(np.any((pixels[240:,:,0] > 150) & (pixels[240:,:,1] < 80)))

    def test_decode_applies_exif_orientation_transpose(self):
        import io
        image = Image.new('RGB', (120, 60), (200, 200, 200))
        ImageDraw.Draw(image).rectangle((0, 0, 30, 20), fill=(255, 0, 0))
        exif = image.getexif()
        exif[0x0112] = 6  # Rotate 90 CW -> portrait 60x120
        buf = io.BytesIO()
        image.save(buf, format='JPEG', exif=exif.tobytes())
        decoded = decode(buf.getvalue())
        self.assertEqual(decoded.size, (60, 120))
        self.assertGreater(decoded.getpixel((55, 5))[0], 180)

    def test_finalize_preserves_product_subtokens_and_low_confidence_surface_print(self):
        source = Image.new('RGB', (240, 400), (230, 230, 230))
        generated = source.copy()
        draw = ImageDraw.Draw(generated)
        draw.rectangle((40, 40, 120, 80), fill=(20, 20, 20))
        draw.rectangle((40, 140, 120, 180), fill=(20, 20, 20))
        draw.rectangle((40, 260, 120, 300), fill=(20, 20, 20))
        actual = [
            {'sourceText': '500ml', 'confidence': 0.98, 'polygon': [[35, 35], [125, 35], [125, 85], [35, 85]]},
            {'sourceText': 'S02', 'confidence': 0.55, 'polygon': [[35, 135], [125, 135], [125, 185], [35, 185]]},
            {'sourceText': 'HOT SALE', 'confidence': 0.96, 'polygon': [[35, 255], [125, 255], [125, 305], [35, 305]]},
        ]
        with patch('layout.validate_copy', return_value={}), patch('layout.render_text', side_effect=lambda clean, *args: clean):
            result = finalize(source, generated, [], [], actual, ['OPUS 500ml'], 'unused.ttf')
        # Product mark '500ml' (substring of 'OPUS 500ml') and low-confidence 'S02' stay untouched
        self.assertLess(result.getpixel((80, 60))[0], 40)
        self.assertLess(result.getpixel((80, 160))[0], 40)
        # High-confidence stray marketing banner 'HOT SALE' is erased
        self.assertGreater(min(result.getpixel((80, 280))), 200)


if __name__ == "__main__":
    unittest.main()
