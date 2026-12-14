import tempfile
import unittest
from pathlib import Path

import cv2
import numpy as np

from worker import load_lazy


class FrameGeometryTest(unittest.TestCase):
    def test_sam_input_and_prompt_coordinates_use_separate_sizes(self):
        for h, w in [(432, 768), (768, 432), (511, 511), (1024, 1024)]:
            with self.subTest(height=h, width=w), tempfile.TemporaryDirectory() as folder:
                image = np.zeros((h, w, 3), dtype=np.uint8)
                image[:h // 2, w // 2:] = 255
                self.assertTrue(cv2.imwrite(str(Path(folder) / '000000.jpg'), image))
                frames, height, width = load_lazy(folder, 1024, True)
                self.assertEqual((height, width), (h, w))
                frame = frames[0]
                self.assertEqual(tuple(frame.shape), (3, 1024, 1024))
                self.assertGreater(float(frame[:, 256, 768].min()), 0)
                self.assertLess(float(frame[:, 768, 256].max()), 0)
