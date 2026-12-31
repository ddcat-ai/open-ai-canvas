package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ManifestVoices struct {
	System          map[string]string   `json:"system"`
	ActivationHours int                 `json:"activationHours,omitempty"`
	SuccessPath     string              `json:"successPath"`
	SuccessValue    string              `json:"successValue"`
	Clone           *VoiceOperation     `json:"clone,omitempty"`
	Design          *VoiceOperation     `json:"design,omitempty"`
	List            *VoiceListOperation `json:"list,omitempty"`
}

type VoiceSampleLimits struct {
	Formats    []string `json:"formats"`
	MaxBytes   int64    `json:"maxBytes"`
	MinSeconds int      `json:"minSeconds"`
	MaxSeconds int      `json:"maxSeconds"`
}

type VoiceOperation struct {
	Sample       *VoiceSampleLimits `json:"sample,omitempty"`
	Upload       *ManifestUpload    `json:"upload,omitempty"`
	UploadIDType string             `json:"uploadIdType,omitempty"`
	Create       ManifestOperation  `json:"create"`
	Response     VoiceResponse      `json:"response"`
	PreviewLimit int                `json:"previewLimit"`
}

type VoiceResponse struct {
	VoiceID  any    `json:"voiceId"`
	Preview  any    `json:"preview,omitempty"`
	Encoding string `json:"encoding,omitempty"`
}

type VoiceListOperation struct {
	Create         ManifestOperation `json:"create"`
	Collections    map[string]string `json:"collections"`
	ItemIDPath     string            `json:"itemIdPath"`
	HasMorePath    string            `json:"hasMorePath"`
	NextCursorPath string            `json:"nextCursorPath"`
}

func (v *ManifestVoices) Operation(action string) *VoiceOperation {
	switch action {
	case "clone":
		return v.Clone
	case "design":
		return v.Design
	default:
		return nil
	}
}

func validateVoiceOperations(p ManifestProvider) error {
	v := p.Voices
	if !hasCapability(p.Capabilities, CapabilityAudio) || v.SuccessPath == "" || v.SuccessValue == "" || v.ActivationHours < 0 || v.ActivationHours > 87600 || (v.Clone == nil && v.Design == nil) {
		return errors.New("requires audio, success check and a creation operation")
	}
	for id, label := range v.System {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(label) == "" {
			return errors.New("invalid system voice")
		}
	}
	for _, action := range []string{"clone", "design"} {
		op := v.Operation(action)
		if op == nil {
			continue
		}
		if err := validateProviderNamedOperation(p.ID, action, &op.Create, false); err != nil {
			return err
		}
		if op.Response.VoiceID == nil || op.PreviewLimit <= 0 {
			return fmt.Errorf("%s requires voiceId and previewLimit", action)
		}
		if op.Response.Preview != nil && op.Response.Encoding != "url" && op.Response.Encoding != "hex" && op.Response.Encoding != "base64" {
			return errors.New("unsupported preview encoding")
		}
		if action == "design" {
			if op.Sample != nil || op.Upload != nil {
				return errors.New("design cannot upload a sample")
			}
			continue
		}
		l := op.Sample
		if l == nil || len(l.Formats) == 0 || l.MaxBytes <= 0 || l.MinSeconds <= 0 || l.MaxSeconds < l.MinSeconds {
			return errors.New("invalid cloning sample limits")
		}
		if op.Upload != nil {
			if err := validateProviderNamedOperation(p.ID, "clone upload", &op.Upload.ManifestOperation, false); err != nil {
				return err
			}
			if op.Upload.ID == nil || (op.UploadIDType != "int64" && op.UploadIDType != "string") {
				return errors.New("invalid clone upload id mapping")
			}
		}
	}
	if list := v.List; list != nil {
		if err := validateProviderNamedOperation(p.ID, "voice list", &list.Create, false); err != nil {
			return err
		}
		if list.ItemIDPath == "" || len(list.Collections) == 0 || (list.HasMorePath == "") != (list.NextCursorPath == "") {
			return errors.New("invalid voice list mapping")
		}
		for action, collection := range list.Collections {
			if v.Operation(action) == nil || collection == "" {
				return errors.New("invalid voice collection")
			}
		}
	}
	return nil
}

// VoiceRequest keeps sample bytes and provider identifiers out of public task inputs.
type VoiceRequest struct {
	Model, Description, PreviewText, AllocatedVoiceID string
	Sample                                            MediaReference
	UploadID                                          any
	Collection, Cursor                                string
}

func (r VoiceRequest) env() map[string]any {
	m := manifestMediaValues([]MediaReference{r.Sample})[0].(map[string]any)
	m["uploadId"] = r.UploadID
	return map[string]any{"media": m, "request": map[string]any{
		"model": r.Model, "description": r.Description, "previewText": r.PreviewText,
		"allocatedVoiceId": r.AllocatedVoiceID, "collection": r.Collection, "cursor": r.Cursor,
	}}
}

func (r VoiceRequest) Build(op ManifestOperation, auth ManifestAuth) (RequestSpec, error) {
	return renderManifestOperation(op, auth, GenerationRequest{Model: r.Model}, "", r.env())
}

var ErrVoiceRejected = errors.New("上游拒绝音色请求")

func (v *ManifestVoices) DecodeResponse(body []byte) (map[string]any, error) {
	// Upload IDs are int64. Going through float64 before rendering the clone request loses digits.
	var obj map[string]any
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	if err := d.Decode(&obj); err != nil || !json.Valid(body) {
		return nil, errors.New("音色接口未返回有效 JSON")
	}
	code := pathValue(obj, v.SuccessPath)
	if code == nil {
		return nil, errors.New("音色接口缺少业务状态")
	}
	if fmt.Sprint(code) != v.SuccessValue {
		return nil, ErrVoiceRejected
	}
	return obj, nil
}

func (v *ManifestVoices) ParseUpload(body []byte) (any, error) {
	obj, err := v.DecodeResponse(body)
	if err != nil {
		return nil, err
	}
	value, err := evaluateManifestValue(v.Clone.Upload.ID, map[string]any{"response": obj})
	if err != nil {
		return nil, err
	}
	if v.Clone.UploadIDType == "int64" {
		if n, ok := value.(json.Number); ok {
			if id, err := n.Int64(); err == nil && id > 0 {
				return id, nil
			}
		}
	} else if id, ok := value.(string); ok && strings.TrimSpace(id) != "" {
		return id, nil
	}
	return nil, errors.New("上游未返回有效的样本文件 ID")
}

func (v *ManifestVoices) ParseCreated(op *VoiceOperation, req VoiceRequest, body []byte) (string, string, error) {
	obj, err := v.DecodeResponse(body)
	if err != nil {
		return "", "", err
	}
	env := req.env()
	env["response"] = obj
	value, err := evaluateManifestValue(op.Response.VoiceID, env)
	id, ok := value.(string)
	if err != nil || !ok || strings.TrimSpace(id) == "" {
		return "", "", errors.New("音色创建响应缺少有效 ID")
	}
	return id, manifestResponseString(op.Response.Preview, env), nil
}

func (v *ManifestVoices) ParseList(collection string, body []byte) ([]string, string, error) {
	obj, err := v.DecodeResponse(body)
	if err != nil {
		return nil, "", err
	}
	rows, ok := pathValue(obj, collection).([]any)
	if !ok {
		return nil, "", errors.New("上游音色列表格式错误")
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		id, ok := pathValue(object(row), v.List.ItemIDPath).(string)
		if !ok || id == "" {
			return nil, "", errors.New("上游音色列表缺少 ID")
		}
		ids = append(ids, id)
	}
	if v.List.HasMorePath != "" {
		more, ok := pathValue(obj, v.List.HasMorePath).(bool)
		if !ok {
			return nil, "", errors.New("音色列表缺少分页状态")
		}
		if more {
			next, ok := pathValue(obj, v.List.NextCursorPath).(string)
			if !ok || next == "" {
				return nil, "", errors.New("音色列表缺少下一页游标")
			}
			return ids, next, nil
		}
	}
	return ids, "", nil
}
