// Package imagegrid plans conservative image-grid crops without decoding,
// storing or altering the source image. Callers must require split-grid intent.
package imagegrid

import (
	"fmt"
	"image"
	"math"
)

// Plan describes original source coordinates. Cells are in row-major order.
type Plan struct {
	Rows        int
	Columns     int
	ContentRect image.Rectangle
	Cells       []image.Rectangle
	Evidence    string
}

type boundary struct {
	start, end int // A zero-width interval is a seam with no separator pixels.
	score      float64
}

// Detect accepts only a unique, regular 2x2 or 3x3 layout with independent
// content on both sides of every boundary. Model names and requested output
// counts are deliberately absent. Ambiguous images remain unsplit.
func Detect(src image.Image) (Plan, bool) {
	if src == nil || src.Bounds().Dx() < 64 || src.Bounds().Dy() < 64 {
		return Plan{}, false
	}
	if src.Bounds().Dx() > 16384 || src.Bounds().Dy() > 16384 || int64(src.Bounds().Dx())*int64(src.Bounds().Dy()) > 64*1024*1024 {
		return Plan{}, false
	}
	content, ok := trimBlackFrame(src, src.Bounds())
	if !ok {
		return Plan{}, false
	}
	var candidates []Plan
	for _, count := range []int{2, 3} {
		if result, valid := detectCandidate(src, content, count); valid {
			candidates = append(candidates, result)
		}
	}
	// Competing regular layouts indicate repeated scene structure or a collage
	// whose intended subdivision cannot be established by pixels alone.
	if len(candidates) != 1 {
		return Plan{}, false
	}
	return candidates[0], true
}

func detectCandidate(src image.Image, content image.Rectangle, count int) (Plan, bool) {
	if min(content.Dx(), content.Dy())/count < 24 {
		return Plan{}, false
	}
	vertical, ok := findBoundaries(src, content, count, true)
	if !ok {
		return Plan{}, false
	}
	horizontal, ok := findBoundaries(src, content, count, false)
	if !ok {
		return Plan{}, false
	}
	xs, ok := cellIntervals(content.Min.X, content.Max.X, vertical)
	if !ok {
		return Plan{}, false
	}
	ys, ok := cellIntervals(content.Min.Y, content.Max.Y, horizontal)
	if !ok {
		return Plan{}, false
	}
	plan := Plan{Rows: count, Columns: count, ContentRect: content}
	for _, y := range ys {
		for _, x := range xs {
			rect, valid := trimBlackFrame(src, image.Rect(x[0], y[0], x[1], y[1]))
			if !valid || min(rect.Dx(), rect.Dy()) < 20 {
				return Plan{}, false
			}
			plan.Cells = append(plan.Cells, rect)
		}
	}
	score := math.Inf(1)
	separators := 0
	for _, line := range append(vertical, horizontal...) {
		score = math.Min(score, line.score)
		if line.end > line.start {
			separators++
		}
	}
	plan.Evidence = fmt.Sprintf("pixel-seams-v2:%dx%d;boundaries=%d;uniform-bands=%d;minimum-strength=%.2f", count, count, 2*(count-1), separators, score)
	return plan, true
}

func findBoundaries(src image.Image, rect image.Rectangle, count int, vertical bool) ([]boundary, bool) {
	axisStart, axisEnd := rect.Min.X, rect.Max.X
	if !vertical {
		axisStart, axisEnd = rect.Min.Y, rect.Max.Y
	}
	length := axisEnd - axisStart
	search := max(2, length/80)
	lines := make([]boundary, 0, count-1)
	for index := 1; index < count; index++ {
		expected := axisStart + length*index/count
		best := boundary{}
		seen := make(map[[2]int]bool)
		var options, bands []boundary
		for position := expected - search; position <= expected+search; position++ {
			line := separatorAt(src, rect, position, vertical)
			key := [2]int{line.start, line.end}
			if seen[key] || line.start <= axisStart+4 || line.end >= axisEnd-4 {
				continue
			}
			seen[key] = true
			options = append(options, line)
			if line.end > line.start {
				bands = append(bands, line)
			}
		}
		for pass, score := range []func(image.Image, image.Rectangle, boundary, int, bool) float64{sharpBoundaryStrength, resizedBoundaryStrength} {
			for _, line := range options {
				if line.start == line.end && touchesBand(line.start, bands) {
					continue
				}
				line.score = score(src, rect, line, count, vertical)
				prefer := line.score > best.score
				if pass == 1 && line.score >= 1 && best.score >= 1 {
					// Resampling spreads one seam over neighbouring pixels. Once
					// both have evidence, prefer the regular boundary's centre.
					delta := math.Abs(float64(line.start+line.end)/2 - float64(expected))
					bestDelta := math.Abs(float64(best.start+best.end)/2 - float64(expected))
					prefer = delta < bestDelta || delta == bestDelta && line.score > best.score
				}
				if prefer {
					best = line
				}
			}
			if best.score >= 1 {
				break // Exact sharp evidence takes priority over a blurred neighbour.
			}
		}
		if best.score < 1 {
			return nil, false
		}
		lines = append(lines, best)
	}
	return lines, true
}

// The edge of a separator is not a second, stronger image boundary. In
// particular, dark mullions must be judged across the whole bar rather than
// by the large brightness jump between the bar and its surrounding scene.
func touchesBand(position int, bands []boundary) bool {
	for _, band := range bands {
		if position >= band.start-3 && position <= band.end+3 {
			return true
		}
	}
	return false
}

// A natural dark cross can have uniform bars too. Uniformity alone never
// establishes a grid: seam evidence must also find discontinuous content
// across the entire bar, separately in each proposed neighbouring tile.
func separatorAt(src image.Image, rect image.Rectangle, position int, vertical bool) boundary {
	line := boundary{start: position, end: position}
	colour, uniform := uniformLine(src, rect, position, vertical)
	if !uniform {
		return line
	}
	axisStart, axisEnd := rect.Min.X, rect.Max.X
	if !vertical {
		axisStart, axisEnd = rect.Min.Y, rect.Max.Y
	}
	limit := max(2, (axisEnd-axisStart)/12)
	start, end := position, position+1
	for start > axisStart && end-start <= limit {
		other, valid := uniformLine(src, rect, start-1, vertical)
		if !valid || distance(colour, other) > 8 {
			break
		}
		start--
	}
	for end < axisEnd && end-start <= limit {
		other, valid := uniformLine(src, rect, end, vertical)
		if !valid || distance(colour, other) > 8 {
			break
		}
		end++
	}
	if end-start > limit {
		return line
	}
	return boundary{start: start, end: end}
}

func sharpBoundaryStrength(src image.Image, rect image.Rectangle, line boundary, count int, vertical bool) float64 {
	spanStart, spanEnd := rect.Min.Y, rect.Max.Y
	if !vertical {
		spanStart, spanEnd = rect.Min.X, rect.Max.X
	}
	weakest := math.Inf(1)
	for segment := 0; segment < count; segment++ {
		start := spanStart + (spanEnd-spanStart)*segment/count
		end := spanStart + (spanEnd-spanStart)*(segment+1)/count
		margin := max(3, (end-start)/10)
		start, end = start+margin, end-margin
		if start >= end {
			return 0
		}
		var jump, baseline float64
		supported, samples := 0, min(48, end-start)
		for sample := 0; sample < samples; sample++ {
			along := start + (end-start)*sample/samples
			left := pixel(src, line.start-1, along, vertical)
			right := pixel(src, line.end, along, vertical)
			change := distance(left, right)
			local := (distance(left, pixel(src, line.start-3, along, vertical)) + distance(right, pixel(src, line.end+2, along, vertical))) / 2
			jump += change
			baseline += local
			if change >= 20 && change >= local*2 {
				supported++
			}
		}
		jump /= float64(samples)
		baseline /= float64(samples)
		if supported*100 < samples*65 || jump < 28 || jump < baseline*2.5 {
			return 0
		}
		weakest = math.Min(weakest, math.Min(jump/28, jump/math.Max(1, baseline*2.5)))
	}
	return weakest
}

// Resized image seams span several pixels. Compare across those pixels
// against equally spaced neighbours, and reject continuous scene profiles.
// Merely lowering the adjacent-pixel threshold would accept natural edges.
func resizedBoundaryStrength(src image.Image, rect image.Rectangle, line boundary, count int, vertical bool) float64 {
	spanStart, spanEnd := rect.Min.Y, rect.Max.Y
	axisStart, axisEnd := rect.Min.X, rect.Max.X
	if !vertical {
		spanStart, spanEnd = rect.Min.X, rect.Max.X
		axisStart, axisEnd = rect.Min.Y, rect.Max.Y
	}
	best := 0.0
	for offset := 1; offset <= 3; offset++ {
		leftAt, rightAt := line.start-1-offset, line.end+offset
		spacing := rightAt - leftAt
		if leftAt-spacing < axisStart || rightAt+spacing >= axisEnd {
			continue
		}
		weakest, strongSegments := math.Inf(1), 0
		for segment := 0; segment < count; segment++ {
			start := spanStart + (spanEnd-spanStart)*segment/count
			end := spanStart + (spanEnd-spanStart)*(segment+1)/count
			margin := max(3, (end-start)/10)
			start, end = start+margin, end-margin
			samples := min(64, end-start)
			var jump, baseline float64
			var leftSum, rightSum, leftSquares, rightSquares, products rgb
			supported := 0
			for sample := 0; sample < samples; sample++ {
				along := start + (end-start)*sample/samples
				left, right := pixel(src, leftAt, along, vertical), pixel(src, rightAt, along, vertical)
				change := distance(left, right)
				local := (distance(left, pixel(src, leftAt-spacing, along, vertical)) + distance(right, pixel(src, rightAt+spacing, along, vertical))) / 2
				jump += change
				baseline += local
				if change >= 12 && change >= local*1.35 {
					supported++
				}
				leftSum = add(leftSum, left)
				rightSum = add(rightSum, right)
				leftSquares = add(leftSquares, multiply(left, left))
				rightSquares = add(rightSquares, multiply(right, right))
				products = add(products, multiply(left, right))
			}
			jump /= float64(samples)
			baseline /= float64(samples)
			correlation := profileCorrelation(leftSum, rightSum, leftSquares, rightSquares, products, float64(samples))
			ratio := jump / math.Max(1, baseline)
			minimumRatio := 1.35
			if count == 2 {
				minimumRatio = 1.6
			}
			if jump < 18 || ratio < minimumRatio || supported*100 < samples*35 || correlation > 0.82 {
				weakest = 0
				break
			}
			if ratio >= 1.8 {
				strongSegments++
			}
			weakest = math.Min(weakest, math.Min(jump/18, ratio/minimumRatio))
		}
		if strongSegments >= 2 {
			best = math.Max(best, weakest)
		}
	}
	return best
}

func add(a, b rgb) rgb      { return rgb{a.r + b.r, a.g + b.g, a.b + b.b} }
func multiply(a, b rgb) rgb { return rgb{a.r * b.r, a.g * b.g, a.b * b.b} }

func profileCorrelation(left, right, leftSquares, rightSquares, products rgb, samples float64) float64 {
	variance := func(sum, squares rgb) float64 {
		return squares.r + squares.g + squares.b - (sum.r*sum.r+sum.g*sum.g+sum.b*sum.b)/samples
	}
	covariance := products.r + products.g + products.b - (left.r*right.r+left.g*right.g+left.b*right.b)/samples
	denominator := math.Sqrt(math.Max(0, variance(left, leftSquares)) * math.Max(0, variance(right, rightSquares)))
	if denominator < 1 {
		return 1 // Flat or degenerate profiles provide no independent texture evidence.
	}
	return covariance / denominator
}

func cellIntervals(start, end int, lines []boundary) ([][2]int, bool) {
	intervals := make([][2]int, 0, len(lines)+1)
	for _, line := range lines {
		if line.start <= start || line.end < line.start {
			return nil, false
		}
		intervals = append(intervals, [2]int{start, line.start})
		start = line.end
	}
	if start >= end {
		return nil, false
	}
	intervals = append(intervals, [2]int{start, end})
	minimum, maximum := math.MaxInt, 0
	for _, interval := range intervals {
		minimum = min(minimum, interval[1]-interval[0])
		maximum = max(maximum, interval[1]-interval[0])
	}
	if maximum-minimum > max(2, maximum/20) {
		return nil, false
	}
	return intervals, true
}

type rgb struct{ r, g, b float64 }

func pixel(src image.Image, across, along int, vertical bool) rgb {
	x, y := across, along
	if !vertical {
		x, y = along, across
	}
	r, g, b, _ := src.At(x, y).RGBA()
	return rgb{float64(r >> 8), float64(g >> 8), float64(b >> 8)}
}

func distance(a, b rgb) float64 {
	return (math.Abs(a.r-b.r) + math.Abs(a.g-b.g) + math.Abs(a.b-b.b)) / 3
}

func uniformLine(src image.Image, rect image.Rectangle, position int, vertical bool) (rgb, bool) {
	start, end := rect.Min.Y, rect.Max.Y
	if !vertical {
		start, end = rect.Min.X, rect.Max.X
	}
	samples := end - start
	var mean rgb
	for index := 0; index < samples; index++ {
		value := pixel(src, position, start+(end-start)*index/samples, vertical)
		mean.r += value.r
		mean.g += value.g
		mean.b += value.b
	}
	mean.r /= float64(samples)
	mean.g /= float64(samples)
	mean.b /= float64(samples)
	for index := 0; index < samples; index++ {
		if distance(mean, pixel(src, position, start+(end-start)*index/samples, vertical)) > 5 {
			return rgb{}, false
		}
	}
	return mean, true
}

// Strip only continuous full-axis near-black lines from the outside. An
// oversized dark region is not evidence of a letterbox and rejects the crop.
func trimBlackFrame(src image.Image, original image.Rectangle) (image.Rectangle, bool) {
	result := original
	limitX, limitY := max(1, original.Dx()/6), max(1, original.Dy()/6)
	// A small isolated corner watermark may sit inside a genuine black frame.
	// Require a completely black gap between that mark and the image content;
	// a thin feature continuing into the image must never be discarded.
	for pass := 0; pass < 4; pass++ {
		before := result
		for _, side := range []struct{ vertical, end bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
			remaining := limitY
			position := result.Min.Y
			if side.vertical {
				remaining, position = limitX, result.Min.X
				if side.end {
					remaining -= original.Max.X - result.Max.X
					position = result.Max.X - 1
				} else {
					remaining -= result.Min.X - original.Min.X
				}
			} else if side.end {
				remaining -= original.Max.Y - result.Max.Y
				position = result.Max.Y - 1
			} else {
				remaining -= result.Min.Y - original.Min.Y
			}
			for !result.Empty() && blackLine(src, result, position, side.vertical) {
				result = cropFrameSide(result, side.vertical, side.end, 1)
				remaining--
				if remaining < 0 {
					return image.Rectangle{}, false
				}
				if side.end {
					position--
				} else {
					position++
				}
			}
			removed := isolatedFrameMark(src, result, side.vertical, side.end, remaining)
			result = cropFrameSide(result, side.vertical, side.end, removed)
		}
		if result == before {
			break
		}
	}
	return result, !result.Empty()
}

func cropFrameSide(rect image.Rectangle, vertical, fromEnd bool, amount int) image.Rectangle {
	if vertical {
		if fromEnd {
			rect.Max.X -= amount
		} else {
			rect.Min.X += amount
		}
	} else if fromEnd {
		rect.Max.Y -= amount
	} else {
		rect.Min.Y += amount
	}
	return rect
}

func isolatedFrameMark(src image.Image, rect image.Rectangle, vertical, fromEnd bool, limit int) int {
	axisStart, axisEnd, spanStart, spanEnd := rect.Min.Y, rect.Max.Y, rect.Min.X, rect.Max.X
	if vertical {
		axisStart, axisEnd, spanStart, spanEnd = rect.Min.X, rect.Max.X, rect.Min.Y, rect.Max.Y
	}
	seenMark, gap, removed := false, 0, 0
	for step := 0; step <= limit && step < axisEnd-axisStart; step++ {
		position := axisStart + step
		if fromEnd {
			position = axisEnd - 1 - step
		}
		foreground, first, last := 0, spanEnd, spanStart
		for along := spanStart; along < spanEnd; along++ {
			value := pixel(src, position, along, vertical)
			if value.r > 12 || value.g > 12 || value.b > 12 {
				foreground++
				first, last = min(first, along), max(last, along)
			}
		}
		if foreground == 0 {
			gap++
		} else if foreground*10 <= spanEnd-spanStart && (last < spanStart+(spanEnd-spanStart)/8 || first >= spanEnd-(spanEnd-spanStart)/8) {
			seenMark, gap = true, 0
		} else {
			break
		}
		removed++
	}
	if seenMark && gap >= 3 && removed <= limit {
		return removed
	}
	return 0
}

func blackLine(src image.Image, rect image.Rectangle, position int, vertical bool) bool {
	start, end := rect.Min.Y, rect.Max.Y
	if !vertical {
		start, end = rect.Min.X, rect.Max.X
	}
	// Inspect every pixel: sampling must never discard a thin content feature.
	for along := start; along < end; along++ {
		value := pixel(src, position, along, vertical)
		if value.r > 12 || value.g > 12 || value.b > 12 {
			return false
		}
	}
	return end > start
}
