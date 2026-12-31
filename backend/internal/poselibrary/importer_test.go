package poselibrary

import (
	"strings"
	"testing"
)

func TestParseImportPackRejectsEmptyAndNonJSON(t *testing.T) {
	for _, data := range [][]byte{nil, []byte(" \n\t"), []byte("\xef\xbb\xbf  ")} {
		if _, err := parseImportPack(data); err == nil || err.Error() != "导入文件为空" {
			t.Fatalf("parseImportPack(%q) err = %v, want 导入文件为空", data, err)
		}
	}
	for _, data := range [][]byte{[]byte("null"), []byte(`"text"`), []byte("123")} {
		if _, err := parseImportPack(data); err == nil || err.Error() != "导入文件必须是 JSON" {
			t.Fatalf("parseImportPack(%q) err = %v, want 导入文件必须是 JSON", data, err)
		}
	}
}

func TestParseImportPackUpstreamPose(t *testing.T) {
	pack, err := parseImportPack([]byte(`[
		{"id":"full_single_P001_front","姿势名称":"正面","体系":"全身","分类":"站姿","姿势编号":"P001","角度":"正面","缩略图":"t.jpg","原图":"i.jpg"},
		{"id":"noseparator","姿势名称":"无下划线","体系":"","分类":"","姿势编号":"","角度":"特写","缩略图":"","原图":"a/b.jpg"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if pack.format != SourceAIPoseGalleryZH {
		t.Fatalf("format = %q", pack.format)
	}
	if pack.source.Key != SourceAIPoseGalleryZH || pack.source.Name == "" || pack.source.Attribution == "" || pack.source.Homepage == "" {
		t.Fatalf("source = %+v", pack.source)
	}
	if len(pack.entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(pack.entries))
	}
	first := pack.entries[0]
	if first.key != "full_single_P001_front" || first.group != "full_single_P001" || first.name != "正面" || first.code != "P001" || first.system != "全身" || first.category != "站姿" || first.angle != "正面" || first.thumb != "t.jpg" || first.image != "i.jpg" {
		t.Fatalf("first entry = %+v", first)
	}
	if second := pack.entries[1]; second.group != "noseparator" {
		t.Fatalf("second group = %q, want noseparator", second.group)
	}
}

func TestParseImportPackUpstreamPoseRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		data string
		want string
	}{
		{`[{"id":`, "无法解析姿势 JSON"},
		{`[]`, "文件不是 ai-pose-gallery-zh 的 pose-zh.json"},
		{`[{"id":"x"}]`, "文件不是 ai-pose-gallery-zh 的 pose-zh.json"},
	}
	for _, tc := range cases {
		if _, err := parseImportPack([]byte(tc.data)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("parseImportPack(%s) err = %v, want %s", tc.data, err, tc.want)
		}
	}
}

func TestParseImportPackGenericPack(t *testing.T) {
	pack, err := parseImportPack([]byte(`{
		"format":"yingce-pose-library",
		"version":1,
		"source":{"key":"my-pack","name":"  ","attribution":"by","homepage":"https://x","baseUrl":" https://cdn "},
		"items":[
			{"key":"k1","group":"g1","code":"c","system":"s","category":"cat","name":"n","angle":"正面","thumb":"t","image":"i","keywords":["a","b"]},
			{"key":"k2","group":"  ","name":"n2"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if pack.format != PackFormat {
		t.Fatalf("format = %q", pack.format)
	}
	if pack.source.Key != "my-pack" || pack.source.Name != "my-pack" || pack.source.Attribution != "by" || pack.source.Homepage != "https://x" || pack.source.BaseURL != "https://cdn" {
		t.Fatalf("source = %+v", pack.source)
	}
	if len(pack.entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(pack.entries))
	}
	first := pack.entries[0]
	if first.group != "g1" || first.name != "n" || first.angle != "正面" || strings.Join(first.keywords, ",") != "a,b" {
		t.Fatalf("first entry = %+v", first)
	}
	if second := pack.entries[1]; second.group != "k2" {
		t.Fatalf("second group = %q, want k2", second.group)
	}
}

func TestParseImportPackGenericPackRejectsInvalidHeaderAndSourceKey(t *testing.T) {
	cases := []struct {
		data string
		want string
	}{
		{`{"format":"wrong","version":1}`, "姿势包须声明"},
		{`{"format":"yingce-pose-library","version":2}`, "姿势包须声明"},
		{`{"format":"yingce-pose-library","version":1,"source":{"key":"custom"}}`, "source.key"},
		{`{"format":"yingce-pose-library","version":1,"source":{"key":"A!"}}`, "source.key"},
		{`{"format":"yingce-pose-library","version":1,"source":{"key":"x"}}`, "source.key"},
		{`{bad`, "无法解析姿势包 JSON"},
	}
	for _, tc := range cases {
		if _, err := parseImportPack([]byte(tc.data)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("parseImportPack(%s) err = %v, want %s", tc.data, err, tc.want)
		}
	}
}

func TestParseImportPackGenericPackClipsLongSourceName(t *testing.T) {
	pack, err := parseImportPack([]byte(`{"format":"yingce-pose-library","version":1,"source":{"key":"my_pack","name":"` + strings.Repeat("长", 130) + `"},"items":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if count := len([]rune(pack.source.Name)); count != 120 {
		t.Fatalf("name runes = %d, want 120", count)
	}
	if pack.entries != nil {
		t.Fatalf("entries = %v, want nil", pack.entries)
	}
}

func TestValidSourceKeyBounds(t *testing.T) {
	if validSourceKey("a") || validSourceKey(strings.Repeat("a", 65)) || validSourceKey("a b") {
		t.Fatal("invalid source keys accepted")
	}
	if !validSourceKey("ab") || !validSourceKey(strings.Repeat("a", 64)) || !validSourceKey("a-b_1") {
		t.Fatal("valid source keys rejected")
	}
}

func TestUpstreamGroup(t *testing.T) {
	if got := upstreamGroup("full_single_P001_front"); got != "full_single_P001" {
		t.Fatalf("upstreamGroup = %q", got)
	}
	if got := upstreamGroup("noseparator"); got != "noseparator" {
		t.Fatalf("upstreamGroup = %q", got)
	}
}
