package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/protocol"
)

func TestCheckDeclarativeRequestProtocolRejectsInvalidInputs(t *testing.T) {
	cases := []struct {
		name  string
		build func() RequestProtocolCheck
		want  string
	}{
		{
			name:  "empty manifest",
			build: func() RequestProtocolCheck { check := requestProtocolTestCheck(); check.Manifest = nil; return check },
			want:  "请求协议为空",
		},
		{
			name: "malformed manifest",
			build: func() RequestProtocolCheck {
				check := requestProtocolTestCheck()
				check.Manifest = json.RawMessage("{")
				return check
			},
			want: "请求协议 JSON 无效",
		},
		{
			name: "unknown operator",
			build: func() RequestProtocolCheck {
				return editRequestProtocolCheck(t, func(m *protocol.Manifest) {
					m.Contributes.Providers[0].Create.Body = map[string]any{"$unknownOperator": true}
				})
			},
			want: "请求参数映射失败",
		},
		{
			name: "missing response",
			build: func() RequestProtocolCheck {
				check := requestProtocolTestCheck()
				check.Response = nil
				return check
			},
			want: "请提供示例响应",
		},
		{
			name: "invalid response JSON",
			build: func() RequestProtocolCheck {
				check := requestProtocolTestCheck()
				check.Response = json.RawMessage("{")
				return check
			},
			want: "不是有效 JSON",
		},
		{
			name: "unsupported phase",
			build: func() RequestProtocolCheck {
				check := requestProtocolTestCheck()
				check.Phase = "download"
				return check
			},
			want: "只支持 create 或 poll",
		},
		{
			name: "poll without poll operation",
			build: func() RequestProtocolCheck {
				return editRequestProtocolCheck(t, func(m *protocol.Manifest) {
					m.Contributes.Providers[0].Poll = nil
				})
			},
			want: "没有查询接口",
		},
		{
			name: "pending create without task",
			build: func() RequestProtocolCheck {
				check := requestProtocolTestCheck()
				check.Phase = "create"
				check.Response = json.RawMessage(`{"data":{"status":"queued"}}`)
				return check
			},
			want: "缺少任务 ID",
		},
		{
			name: "succeeded without output",
			build: func() RequestProtocolCheck {
				check := requestProtocolTestCheck()
				check.Phase = "create"
				check.Response = json.RawMessage(`{"data":{"status":"SUCCESS","data":{}}}`)
				return check
			},
			want: "没有解析出作品内容",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := checkDeclarativeRequestProtocol(context.Background(), tc.build())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
