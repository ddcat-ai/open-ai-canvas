package imagegrid

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
)

// All panels share a forest palette. Independent light, foliage and terrain
// phases create scene changes without assigning a different colour per tile.
func landscapePixel(x, y, scene int) color.NRGBA {
	phase := float64(scene) * 2.3
	light := 19*math.Sin(float64(x)/13+phase) + 16*math.Cos(float64(y)/17+phase*1.7)
	foliage := 9*math.Sin(float64(x+y)/3.7+phase) + 7*math.Cos(float64(x-y)/5.3-phase)
	terrain := 12 * math.Sin(float64(x)/39+float64(y)/21+phase*0.8)
	shade := light + foliage + terrain
	return color.NRGBA{uint8(85 + shade), uint8(112 + shade*0.9), uint8(76 + shade*0.7), 255}
}

func blurForResizing(src *image.NRGBA) *image.NRGBA {
	result := image.NewNRGBA(src.Bounds())
	for y := src.Bounds().Min.Y; y < src.Bounds().Max.Y; y++ {
		for x := src.Bounds().Min.X; x < src.Bounds().Max.X; x++ {
			var r, g, b int
			for _, delta := range []image.Point{{0, 0}, {0, 0}, {-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				value := src.NRGBAAt(min(src.Bounds().Max.X-1, max(src.Bounds().Min.X, x+delta.X)), min(src.Bounds().Max.Y-1, max(src.Bounds().Min.Y, y+delta.Y)))
				r += int(value.R)
				g += int(value.G)
				b += int(value.B)
			}
			result.SetNRGBA(x, y, color.NRGBA{uint8(r / 6), uint8(g / 6), uint8(b / 6), 255})
		}
	}
	return result
}

func TestResizedSimilarPaletteLandscapeEvidence(t *testing.T) {
	for _, count := range []int{2, 3} {
		picture := image.NewNRGBA(image.Rect(11, 19, 332, 322))
		bounds := picture.Bounds()
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				row, column := (y-bounds.Min.Y)*count/bounds.Dy(), (x-bounds.Min.X)*count/bounds.Dx()
				picture.SetNRGBA(x, y, landscapePixel(x-bounds.Min.X-column*bounds.Dx()/count, y-bounds.Min.Y-row*bounds.Dy()/count, 1+row*count+column))
			}
		}
		picture = blurForResizing(picture)
		plan, ok := Detect(picture)
		if count == 3 {
			// These small crops repeat similar foliage profiles: neither axis
			// establishes every boundary reliably. Split intent alone must not
			// turn a weak seam into proof, even though we know the fixture origin.
			if ok {
				t.Fatalf("weak landscape evidence was accepted: %+v", plan)
			}
			continue
		}
		if !ok || plan.Rows != count || plan.Columns != count || len(plan.Cells) != count*count {
			t.Fatalf("resized %dx%d landscape grid was not detected: %+v", count, count, plan)
		}
		if plan.ContentRect != bounds {
			t.Fatalf("non-black landscape content was trimmed: %v", plan.ContentRect)
		}
		// This regression must exercise the wider texture evidence, rather than
		// accidentally reverting to the distinct-palette sharp-edge fixture.
		if sharpBoundaryStrength(picture, bounds, boundary{start: bounds.Min.X + bounds.Dx()/count, end: bounds.Min.X + bounds.Dx()/count}, count, true) >= 1 {
			t.Fatal("landscape fixture unexpectedly has strong adjacent-pixel evidence")
		}
	}
}

func TestRejectContinuousTexturedLandscapesAndWindowGrids(t *testing.T) {
	for _, divisions := range []int{0, 2, 3} {
		picture := image.NewNRGBA(image.Rect(0, 0, 321, 303))
		for y := 0; y < picture.Bounds().Dy(); y++ {
			for x := 0; x < picture.Bounds().Dx(); x++ {
				value := landscapePixel(x, y, 2)
				for index := 1; index < divisions; index++ {
					if abs(x-picture.Bounds().Dx()*index/divisions) <= 1 || abs(y-picture.Bounds().Dy()*index/divisions) <= 1 {
						value = color.NRGBA{A: 255}
					}
				}
				picture.SetNRGBA(x, y, value)
			}
		}
		if plan, ok := Detect(blurForResizing(picture)); ok {
			t.Fatalf("continuous landscape seen through %d-part windows was split: %+v", divisions, plan)
		}
	}
}

func TestBlackFrameCornerMarksRequireAnIsolatingBlackGap(t *testing.T) {
	f := gridFixture(image.Rect(0, 0, 321, 303), 3, 40, 0, 0, color.NRGBA{A: 255})
	// Sparse corner glyphs are inside the frame, separated from scene pixels.
	draw.Draw(f.image, image.Rect(305, 291, 316, 294), image.NewUniform(color.White), image.Point{}, draw.Src)
	plan, ok := Detect(f.image)
	if !ok || plan.ContentRect != f.content {
		t.Fatalf("isolated frame mark prevented a valid grid: %+v", plan)
	}
	assertRects(t, plan.Cells, f.cells)
	// A thin light feature continuing from the scene into the outer edge is
	// actual content, even when most pixels in its rows happen to be black.
	feature := image.NewNRGBA(image.Rect(0, 0, 321, 303))
	draw.Draw(feature, feature.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.Draw(feature, image.Rect(0, 40, 321, 263), image.NewUniform(color.NRGBA{R: 80, G: 90, B: 70, A: 255}), image.Point{}, draw.Src)
	draw.Draw(feature, image.Rect(310, 263, 311, 303), image.NewUniform(color.White), image.Point{}, draw.Src)
	content, valid := trimBlackFrame(feature, feature.Bounds())
	if !valid || content.Max.Y != feature.Bounds().Max.Y {
		t.Fatalf("connected thin content was discarded: %v", content)
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
