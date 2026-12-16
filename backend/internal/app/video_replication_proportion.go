package app

import (
	"encoding/json"
	"fmt"
)

// Coordinates come from the structured observation of one source shot. Do
// not coerce strings, nulls, fractional or out-of-frame values into a crop.
func replicationNormalizedBox(raw any) []int {
	values, ok := raw.([]any)
	if !ok || len(values) != 4 {
		return nil
	}
	box := make([]int, 4)
	for i, v := range values {
		if v == nil {
			return nil
		}
		data, err := json.Marshal(v)
		if err != nil || json.Unmarshal(data, &box[i]) != nil || box[i] < 0 || box[i] > 1000 {
			return nil
		}
	}
	if box[0] >= box[2] || box[1] >= box[3] {
		return nil
	}
	return box
}

const replicationDisplayAspect = "if(gt(sar,0),dar,iw/ih)"

// Compute both lengths from the decoded display aspect. Older FFmpeg keeps
// non-square pixels when fitting coded dimensions, which JPEG readers ignore.
func replicationScaleInside(w, h string) string {
	return fmt.Sprintf("scale=w='max(2,2*round(min(%s,%s*%s)/2))':h='max(2,2*round(min(%s,%s/%s)/2))':flags=lanczos,setsar=1", w, h, replicationDisplayAspect, h, w, replicationDisplayAspect)
}

func replicationFrameScale(edge int) string {
	maxEdge := fmt.Sprintf("min(%d,max(iw,ih))", edge)
	return replicationScaleInside(maxEdge, maxEdge)
}

func replicationPaddedFrame(width, height int) string {
	return replicationScaleInside(fmt.Sprint(width), fmt.Sprint(height)) + fmt.Sprintf(",pad=%d:%d:(ow-iw)/2:(oh-ih)/2", width, height)
}
