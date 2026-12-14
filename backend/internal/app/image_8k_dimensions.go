package app

import "math"

// 标准比例沿用已有 4K 构图。仅在明确请求 8K 时调用，不扩展旧模型的默认预设。
func image8KDimensions(ratio float64) (int, int) {
	for _, entry := range openAIImageDefaultSizeTable {
		w, h, ok := canvasPixels(entry.tierSizes[2])
		if ok && math.Abs(float64(w)/float64(h)-ratio) < 1e-9 {
			return w * 2, h * 2
		}
	}
	step := func(n float64) int { return int(math.Round(n/16)) * 16 }
	w := step(math.Sqrt(image8KMaxPixels * ratio))
	h := step(float64(w) / ratio)
	for max(w, h) > image8KMaxEdge || w*h > image8KMaxPixels {
		if w >= h {
			w -= 16
			h = step(float64(w) / ratio)
		} else {
			h -= 16
			w = step(float64(h) * ratio)
		}
	}
	return w, h
}
