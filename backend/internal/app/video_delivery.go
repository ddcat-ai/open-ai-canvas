package app

import (
	"strings"

	"yingce/backend/internal/protocol"
)

// 下载优先使用内嵌文件。比较时去掉 data URL 头，以便与原始 b64_json 对照，
// 不解码或复制视频内容，也不把文件内容放到回执的 URL 或错误消息中。
type videoAddress struct {
	value  string
	inline bool
}

func videoAddressOf(value string, inline bool) videoAddress {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "data:") {
		inline = true
		if _, content, ok := strings.Cut(value, ","); ok {
			value = strings.TrimSpace(content)
		}
	}
	return videoAddress{value, inline}
}

func deliveredVideoAddress(media protocol.MediaReference) videoAddress {
	if strings.TrimSpace(media.DataURL) != "" {
		return videoAddressOf(media.DataURL, true)
	}
	return videoAddressOf(media.URL, false)
}

// 多条输出即使地址相同也不能用其中一条的用量结算。
type videoDelivery struct {
	single   videoAddress
	multiple map[videoAddress]bool
	known    bool
}

func videoDeliveryFor(result *protocol.Result) videoDelivery {
	if result == nil || len(result.Videos) == 0 {
		return videoDelivery{}
	}
	if len(result.Videos) == 1 {
		single := deliveredVideoAddress(result.Videos[0])
		return videoDelivery{single: single, known: single.value != ""}
	}
	d := videoDelivery{multiple: make(map[videoAddress]bool, len(result.Videos)), known: true}
	for _, ref := range result.Videos {
		address := deliveredVideoAddress(ref)
		d.multiple[address] = true
		d.known = d.known && address.value != ""
	}
	return d
}

func (d videoDelivery) url() string {
	if d.single.inline {
		return ""
	}
	return d.single.value
}

type videoMatch uint8

const (
	noVideoAddress videoMatch = iota
	otherVideo
	deliveredVideo
)

func (d videoDelivery) contains(address videoAddress) bool {
	return address.value != "" && (d.single == address || d.multiple[address])
}

// 插件可从同一对象的多个地址中选择。只核对实际交付项，不用宿主的字段顺序重选。
func (d videoDelivery) directMatch(fields map[string]any) videoMatch {
	match := noVideoAddress
	if len(fields) == 0 {
		return match
	}
	for _, key := range []string{"url", "uri", "video_url", "videoUrl", "output_url", "outputUrl", "result_url", "resultUrl", "file_url", "fileUrl", "download_url", "direct_url", "watermark_url", "dataUrl", "data_url", "b64_json"} {
		value, ok := fields[key].(string)
		if !ok {
			continue
		}
		address := videoAddressOf(value, key == "dataUrl" || key == "data_url" || key == "b64_json")
		if address.value == "" {
			continue
		}
		if d.contains(address) {
			return deliveredVideo
		}
		match = otherVideo
	}
	return match
}

// 地址和用量有时分别在单个包装对象和它的父层。父层已有地址时不被子层覆盖，
// 也不把列表中某个文件的地址提升为任务地址。
func (d videoDelivery) match(fields map[string]any) videoMatch {
	match := d.matchWrapped(fields, 2)
	// 任务本身有独立输出时，旁边的预览只约束自己的用量。当前层有地址则以该地址为准。
	if match == otherVideo && d.known && d.directMatch(fields) == noVideoAddress && d.hasOutput(fields, 3) {
		return noVideoAddress
	}
	return match
}

func (d videoDelivery) matchWrapped(fields map[string]any, depth int) videoMatch {
	match := d.directMatch(fields)
	if match != noVideoAddress || len(fields) == 0 || depth == 0 {
		return match
	}
	for _, key := range []string{"result", "content", "video", "metadata"} {
		if nested, ok := fields[key].(map[string]any); ok {
			switch d.matchWrapped(nested, depth-1) {
			case deliveredVideo:
				return deliveredVideo
			case otherVideo:
				match = otherVideo
			}
		}
	}
	return match
}

// 只沿协议使用的输出容器寻找已交付项。找到成片可以区分整单和旁边的预览，
// 不能反过来把列表中一项的用量当作整单用量。
var videoReceiptChildren = []string{"result", "results", "video", "videos", "video_urls", "content", "metadata",
	"file", "files", "job", "outputs", "generateVideoResponse", "generatedSamples", "generatedVideos",
	"generate_video_response", "generated_samples", "generated_videos", "data", "output"}

func (d videoDelivery) hasOutput(value any, depth int) bool {
	switch item := value.(type) {
	case string:
		return d.contains(videoAddressOf(item, false))
	case []any:
		for _, child := range item {
			if _, nested := child.([]any); !nested && d.hasOutput(child, depth) {
				return true
			}
		}
	case map[string]any:
		if direct := d.directMatch(item); direct != noVideoAddress {
			return direct == deliveredVideo
		}
		if depth > 0 {
			for _, key := range videoReceiptChildren {
				if child, ok := item[key]; ok && d.hasOutput(child, depth-1) {
					return true
				}
			}
		}
	}
	return false
}
