package imagegrid

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
)

type fixture struct {
	image   *image.NRGBA
	content image.Rectangle
	cells   []image.Rectangle
}

// Smooth local gradients, grain, ridges and scene-specific colour fields make
// adjacent pixels correlated, unlike independent panel boundaries. The fixture
// deliberately contains no artificial outline around its image content.
func texturedPixel(x, y, scene int) color.NRGBA {
	palettes := [][3]float64{{160, 53, 38}, {37, 145, 107}, {47, 63, 169}}
	base := palettes[scene%len(palettes)]
	wave := 13*math.Sin(float64(x+scene*17)/17) + 11*math.Cos(float64(y-scene*9)/21)
	ridge := 6 * math.Sin(float64(x+y+scene*31)/8)
	grain := float64((x*7+y*11+scene*13)%7) - 3
	return color.NRGBA{uint8(base[0] + wave + grain), uint8(base[1] + wave/2 + ridge), uint8(base[2] + wave/3 - ridge + grain), 255}
}

func gridFixture(bounds image.Rectangle, count, frame, gap, letterbox int, separator color.NRGBA) fixture {
	picture := image.NewNRGBA(bounds)
	draw.Draw(picture, bounds, image.NewUniform(color.Black), image.Point{}, draw.Src)
	content := bounds.Inset(frame)
	draw.Draw(picture, content, image.NewUniform(separator), image.Point{}, draw.Src)
	intervals := func(start, length int) [][2]int {
		available := length - gap*(count-1)
		var result [][2]int
		for index := 0; index < count; index++ {
			left := start + available*index/count + gap*index
			right := start + available*(index+1)/count + gap*index
			result = append(result, [2]int{left, right})
		}
		return result
	}
	var cells []image.Rectangle
	for row, ys := range intervals(content.Min.Y, content.Dy()) {
		for column, xs := range intervals(content.Min.X, content.Dx()) {
			rect := image.Rect(xs[0], ys[0], xs[1], ys[1])
			draw.Draw(picture, rect, image.NewUniform(color.Black), image.Point{}, draw.Src)
			body := rect.Inset(letterbox)
			for y := body.Min.Y; y < body.Max.Y; y++ {
				for x := body.Min.X; x < body.Max.X; x++ {
					picture.SetNRGBA(x, y, texturedPixel(x-body.Min.X, y-body.Min.Y, row+column))
				}
			}
			cells = append(cells, body)
		}
	}
	return fixture{picture, content, cells}
}

func TestDetectTexturedRegularGrids(t *testing.T) {
	for _, count := range []int{2, 3} {
		for _, frame := range []int{0, 7} {
			for _, gap := range []int{0, 3} {
				for _, separator := range []color.NRGBA{{A: 255}, {R: 240, G: 240, B: 240, A: 255}} {
					t.Run(testName(count, frame, gap, separator.R), func(t *testing.T) {
						f := gridFixture(image.Rect(17, 23, 338, 322), count, frame, gap, 0, separator)
						plan, ok := Detect(f.image)
						if !ok {
							t.Fatal("textured regular grid was not detected")
						}
						if plan.Rows != count || plan.Columns != count || plan.ContentRect != f.content || len(plan.Cells) != count*count {
							t.Fatalf("unexpected plan: %+v", plan)
						}
						assertRects(t, plan.Cells, f.cells)
						if plan.Evidence == "" {
							t.Fatal("accepted plan is missing its pixel evidence")
						}
					})
				}
			}
		}
	}
}

func TestDetectedCellsExcludeTheirOwnBlackLetterboxes(t *testing.T) {
	for _, count := range []int{2, 3} {
		f := gridFixture(image.Rect(0, 0, 327, 309), count, 5, 2, 3, color.NRGBA{A: 255})
		plan, ok := Detect(f.image)
		if !ok {
			t.Fatalf("%dx%d letterboxed grid was not detected", count, count)
		}
		assertRects(t, plan.Cells, f.cells)
		for _, cell := range plan.Cells {
			if blackLine(f.image, cell, cell.Min.X, true) || blackLine(f.image, cell, cell.Max.X-1, true) || blackLine(f.image, cell, cell.Min.Y, false) || blackLine(f.image, cell, cell.Max.Y-1, false) {
				t.Fatalf("cell retains black letterboxing: %v", cell)
			}
		}
	}
}

func TestIntegerBoundariesCoverEveryNonSeparatorPixelExactlyOnce(t *testing.T) {
	for _, count := range []int{2, 3} {
		for _, gap := range []int{0, 3} {
			f := gridFixture(image.Rect(9, 13, 326, 306), count, 5, gap, 0, color.NRGBA{A: 255})
			plan, ok := Detect(f.image)
			if !ok {
				t.Fatal("expected valid grid")
			}
			coverage := make(map[image.Point]int)
			for _, rect := range plan.Cells {
				for y := rect.Min.Y; y < rect.Max.Y; y++ {
					for x := rect.Min.X; x < rect.Max.X; x++ {
						coverage[image.Pt(x, y)]++
					}
				}
			}
			for y := f.image.Bounds().Min.Y; y < f.image.Bounds().Max.Y; y++ {
				for x := f.image.Bounds().Min.X; x < f.image.Bounds().Max.X; x++ {
					point := image.Pt(x, y)
					value := f.image.NRGBAAt(x, y)
					want := 1
					if value.R == 0 && value.G == 0 && value.B == 0 {
						want = 0
					}
					if coverage[point] != want {
						t.Fatalf("grid=%d gap=%d pixel=%v got=%d want=%d", count, gap, point, coverage[point], want)
					}
				}
			}
		}
	}
}

func TestRejectSingleScenesAndNaturalArchitecturalCrosses(t *testing.T) {
	for _, bars := range []bool{false, true} {
		picture := image.NewNRGBA(image.Rect(0, 0, 320, 300))
		for y := 0; y < 300; y++ {
			for x := 0; x < 320; x++ {
				// One continuous facade with smooth lighting, mortar texture and
				// a dark window mullion. Content continues across the mullion.
				shade := float64(x)/10 + 8*math.Sin(float64(y)/30)
				pixel := color.NRGBA{uint8(120 + shade), uint8(135 + shade), uint8(150 + shade), 255}
				if bars && ((x >= 158 && x < 162) || (y >= 148 && y < 152)) {
					pixel = color.NRGBA{A: 255}
				}
				picture.SetNRGBA(x, y, pixel)
			}
		}
		if plan, ok := Detect(picture); ok {
			t.Fatalf("single scene (bars=%v) was incorrectly split: %+v", bars, plan)
		}
	}
}

func TestRejectIrregularCollageAndInsufficientBoundaryEvidence(t *testing.T) {
	f := gridFixture(image.Rect(0, 0, 320, 300), 2, 0, 0, 0, color.NRGBA{A: 255})
	// Relocate the vertical division far from any 2x2/3x3 equal-cell layout.
	for y := 0; y < 300; y++ {
		for x := 160; x < 201; x++ {
			f.image.SetNRGBA(x, y, texturedPixel(x, y, y/150))
		}
	}
	if plan, ok := Detect(f.image); ok {
		t.Fatalf("non-regular collage was split: %+v", plan)
	}
	// A horizontal seam in only one half does not prove a complete grid.
	f = gridFixture(image.Rect(0, 0, 320, 300), 2, 0, 0, 0, color.NRGBA{A: 255})
	for y := 0; y < 300; y++ {
		for x := 160; x < 320; x++ {
			f.image.SetNRGBA(x, y, texturedPixel(x, y, 1))
		}
	}
	if plan, ok := Detect(f.image); ok {
		t.Fatalf("incomplete collage boundary was split: %+v", plan)
	}
}

func TestRejectEmptyTinyAndFeaturelessSources(t *testing.T) {
	if _, ok := Detect(image.NewUniform(color.White)); ok {
		t.Fatal("unbounded source must not be inspected")
	}
	for _, picture := range []image.Image{nil, image.NewNRGBA(image.Rectangle{}), image.NewNRGBA(image.Rect(0, 0, 20, 20)), image.NewUniform(color.Black), image.NewUniform(color.White)} {
		// image.Uniform has enormous bounds; use finite featureless images.
		if uniform, ok := picture.(*image.Uniform); ok {
			bounded := image.NewNRGBA(image.Rect(0, 0, 300, 300))
			draw.Draw(bounded, bounded.Bounds(), uniform, image.Point{}, draw.Src)
			picture = bounded
		}
		if plan, ok := Detect(picture); ok {
			t.Fatalf("unusable image was split: %+v", plan)
		}
	}
}

func TestRejectCompetingRegularLayouts(t *testing.T) {
	f := gridFixture(image.Rect(0, 0, 606, 594), 6, 0, 0, 0, color.NRGBA{A: 255})
	for _, count := range []int{2, 3} {
		if _, ok := detectCandidate(f.image, f.content, count); !ok {
			t.Fatalf("fixture must contain the competing %dx%d evidence", count, count)
		}
	}
	if plan, ok := Detect(f.image); ok {
		t.Fatalf("ambiguous source was split: %+v", plan)
	}
}

func TestDetectionNeverMutatesSourcePixels(t *testing.T) {
	f := gridFixture(image.Rect(0, 0, 313, 297), 2, 5, 3, 2, color.NRGBA{A: 255})
	before := append([]byte(nil), f.image.Pix...)
	if _, ok := Detect(f.image); !ok {
		t.Fatal("expected valid grid")
	}
	if !bytes.Equal(before, f.image.Pix) {
		t.Fatal("detection changed source pixels")
	}
}

func BenchmarkDetectTexturedGrid(b *testing.B) {
	f := gridFixture(image.Rect(0, 0, 2048, 2048), 3, 8, 4, 0, color.NRGBA{A: 255})
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, ok := Detect(f.image); !ok {
			b.Fatal("expected valid grid")
		}
	}
}

func assertRects(t *testing.T, actual, expected []image.Rectangle) {
	t.Helper()
	if len(actual) != len(expected) {
		t.Fatalf("cell count got=%d want=%d", len(actual), len(expected))
	}
	for index := range expected {
		if actual[index] != expected[index] {
			t.Fatalf("cell %d got=%v want=%v", index, actual[index], expected[index])
		}
	}
}

func testName(count, frame, gap int, tone uint8) string {
	return fmt.Sprintf("grid=%d/frame=%d/gap=%d/tone=%d", count, frame, gap, tone)
}
