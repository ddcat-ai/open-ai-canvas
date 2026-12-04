package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

const ecommerceImageOutputInstruction = "请直接使用随请求提交的商品参考图完成这一张图片，返回实际生成的图片。画面文案按以下要求呈现在图片中。"

// A confirmed text-only response has no image or provider job to recover.
// Retry once inside the same task with its original references and billing order.
func runEcommerceReferenceImage(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	result, err := runImageProvider(ctx, input)
	if ctx.Err() != nil || !ecommerceImageTextReply(err) {
		return result, err
	}
	input.Prompt = ecommerceImageOutputInstruction + "\n\n" + input.Prompt
	result, err = runImageProvider(ctx, input)
	if ecommerceImageTextReply(err) {
		err = WrapAppError(http.StatusBadRequest, "模型只返回了文字，这张图未生成。可单独重试。", err)
	}
	return result, err
}

func ecommerceImageTextReply(err error) bool {
	var failure providerHTTPError
	if !errors.As(err, &failure) || failure.StatusCode != http.StatusBadRequest {
		return false
	}
	// Only use the error-only response shape seen on synchronous image edits.
	// Additional payload fields could carry a job, output, or billing usage.
	var payload map[string]json.RawMessage
	if json.Unmarshal([]byte(failure.Body), &payload) != nil || len(payload) != 1 {
		return false
	}
	var detail map[string]json.RawMessage
	if json.Unmarshal(payload["error"], &detail) != nil {
		return false
	}
	for key := range detail {
		switch key {
		case "code", "type", "param", "message":
		default:
			return false
		}
	}
	var code string
	if json.Unmarshal(detail["code"], &code) != nil {
		return false
	}
	if _, classified := providerPayloadErrorCategory(strings.ReplaceAll(strings.ToLower(failure.Body), "invalid_request_error", "")); classified {
		return false
	}
	if !strings.EqualFold(code, "upstream_text_reply") && !strings.EqualFold(code, "gpt_image_upstream_error") {
		return false
	}
	message := providerErrorDetail(failure.Body)
	return !providerChineseModerationRefusal(message) && providerChatReplyInsteadOfImage(code, message)
}

func providerChineseModerationRefusal(message string) bool {
	return strings.Contains(message, "内容安全检查未通过") ||
		(strings.Contains(message, "安全策略") && strings.Contains(message, "拦截")) ||
		(strings.Contains(message, "违反") && (strings.Contains(message, "防护限制") || strings.Contains(message, "内容政策")))
}

// 部分图片网关在模型只回了一段聊天文字时返回 400：让用户先上传照片，或说无法在对话里出图。
// 这不是参数错误。按网关错误码或第一人称的聊天措辞识别，只用来选择固定提示。
func providerChatReplyInsteadOfImage(code, message string) bool {
	if strings.EqualFold(code, "upstream_text_reply") {
		return true
	}
	image := strings.Contains(message, "图片") || strings.Contains(message, "照片") || strings.Contains(message, "图像")
	asksUpload := strings.Contains(message, "请上传") && (strings.Contains(message, "我会") || strings.Contains(message, "我将") || strings.Contains(message, "我可以"))
	chatOnly := strings.Contains(message, "无法") && (strings.Contains(message, "对话") || strings.Contains(message, "聊天"))
	return image && (asksUpload || chatOnly)
}
