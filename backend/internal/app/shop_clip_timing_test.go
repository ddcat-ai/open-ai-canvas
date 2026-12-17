package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const shopClipSampleText = "欢迎使用智能剪辑，今天为大家介绍这款保温杯，它的容量是500毫升。"

func TestShopClipHotwordsAreScopedToCreation(t *testing.T) {
	for _, terms := range [][]string{{""}, {"纯中文热词限制超过十五个字符应该拒绝"}, {"one two three four five six seven eight"}, {strings.Repeat("x", 81)}, {"合并，词条"}, make([]string, 21)} {
		if _, err := shopClipCreatePlan(ShopClipCreateRequest{Title: "商品", Mode: "mix", ASRHotwords: terms}); err == nil {
			t.Fatalf("invalid terms accepted: %v", terms)
		}
	}
	input := ShopClipCreateRequest{Title: "商品标题", Mode: "koubo", ReferenceText: "这里是整段原话"}
	plan, err := shopClipCreatePlan(input)
	if err != nil || plan.ASRHotwords != nil {
		t.Fatalf("unconfirmed reference used: %+v %v", plan.ASRHotwords, err)
	}
	next := plan
	next.ASRHotwords = []string{"其他商品"}
	if shopClipImmutablePlan(plan, next) == nil {
		t.Fatal("changed terms after analysis")
	}
	next = plan
	next.ASRWordTimes = map[int][]transcriptionWord{0: {{Through: 1, StartMs: 0, EndMs: 80}}}
	if shopClipImmutablePlan(plan, next) == nil {
		t.Fatal("client supplied word times")
	}
	input.Mode = "behind"
	input.ASRHotwords = []string{"不应发送"}
	if _, err := shopClipCreatePlan(input); err == nil {
		t.Fatal("accepted words for a mode without ASR")
	}
}

func TestShopClipWordAlignmentAndDirectorCheckpoint(t *testing.T) {
	stream := "data: " + `{"output":{"sentence":{"sentence_id":1,"begin_time":0,"sentence_end":false,"text":"初稿","words":[{"begin_time":0,"end_time":80,"text":"初","fixed":false}]}}}` + "\n\n" +
		"data: " + `{"output":{"sentence":{"sentence_id":1,"begin_time":0,"end_time":9400,"sentence_end":true,"text":"欢迎使用智能剪辑，今天为大家介绍这款保温杯，它的容量是500毫升。","words":[
			{"text":"欢迎使用","begin_time":240,"end_time":800,"fixed":true},
			{"text":"智能剪辑","punctuation":"，","begin_time":800,"end_time":1916,"fixed":true},
			{"text":"今天","begin_time":2861,"end_time":3060,"fixed":true},
			{"text":"为大家","begin_time":3060,"end_time":3540,"fixed":true},
			{"text":"介绍这款","begin_time":3540,"end_time":4350,"fixed":true},
			{"text":"保温杯","punctuation":"，","begin_time":4450,"end_time":5601,"fixed":true},
			{"text":"它的容量是","begin_time":6513,"end_time":7520,"fixed":true},
			{"text":"500","begin_time":7520,"end_time":7880,"fixed":true},
			{"text":"毫升","punctuation":"。","begin_time":7880,"end_time":8409,"fixed":true}]}}}` + "\n\n"
	got, err := decodeClipQianwenASR([]byte(strings.ReplaceAll(stream, "\n\t", " ")), "text/event-stream")
	if err != nil || len(got) != 1 || len(got[0].words) != 9 {
		t.Fatalf("SSE: %+v %v", got, err)
	}
	plan := ShopClipPlan{DurationMs: 9216, AutoRender: true}
	if err := plan.setASRTranscript(got, []shopClipPause{{1000, 2000}, {4200, 5450}}); err != nil {
		t.Fatal(err)
	}
	want := []ShopClipCue{{240, 1916, "欢迎使用智能剪辑，"}, {2861, 5601, "今天为大家介绍这款保温杯，"}, {6513, 8409, "它的容量是500毫升。"}}
	if !reflect.DeepEqual(plan.Transcript, want) {
		t.Fatalf("word boundaries: %+v", plan.Transcript)
	}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var restored ShopClipPlan
	if err = json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	result := shopClipDirectorResult{CaptionMaxChars: 8, Summary: "按原声断句"}
	cues, _, err := applyShopClipDirection(restored, result)
	if err != nil || len(cues) != 4 || cues[0] != want[0] || cues[1] != (ShopClipCue{2861, 3540, "今天为大家"}) || cues[2] != (ShopClipCue{3540, 5601, "介绍这款保温杯，"}) || cues[3] != want[2] {
		t.Fatalf("director changed word timing: %+v %v", cues, err)
	}
	plan.AutoRender = false
	if err := plan.setASRTranscript(got, nil); err != nil || plan.ASRWordTimes != nil {
		t.Fatal("review-only captions must not carry pending director times")
	}
}

func TestShopClipWordAlignmentUsesOnlyReliableFinalWords(t *testing.T) {
	const raw = `{"output":{"sentence":{"sentence_id":1,"begin_time":0,"end_time":2500,"sentence_end":true,"text":"售价99.9元。","words":[{"text":"售价","begin_time":0,"end_time":1000,"fixed":true},{"text":"99.9元","begin_time":1500,"end_time":2200,"punctuation":"。","fixed":true}]}}}`
	for name, replacement := range map[string][2]string{
		"unfinished":    {`"fixed":true`, `"fixed":false`},
		"missing_fixed": {`,"fixed":true`, ""},
		"missing_time":  {`"begin_time":0,"end_time":1000`, `"begin_time":null,"end_time":1000`},
		"outside":       {`"end_time":2200`, `"end_time":2700`},
		"overlap":       {`"begin_time":1500`, `"begin_time":990`},
		"wrong_fact":    {`"text":"99.9元"`, `"text":"199元"`},
		"incomplete":    {`"text":"99.9元"`, `"text":"99.9"`},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(raw, replacement[0], replacement[1], 1)
			segments, err := decodeClipQianwenASR([]byte(body), "application/json")
			want := []timelineTranscriptionSegment{{StartMs: 0, EndMs: 2500, Text: "售价99.9元。"}}
			if err != nil || !reflect.DeepEqual(segments, want) {
				t.Fatalf("lost sentence on bad word metadata: %+v %v", segments, err)
			}
		})
	}
}

func TestShopClipQianwenWordSnapshotPreservesNumberAndPunctuation(t *testing.T) {
	// The provider may return the digits of a single product spec as separate words.
	raw := `{"output":{"sentences":[{"sentence_id":1,"sentence_end":true,"begin_time":0,"end_time":4200,
		"text":"今天为大家介绍这款保温杯，容量500毫升。","words":[
			{"text":"今天","begin_time":0,"end_time":400},
			{"text":"为大家介绍","begin_time":400,"end_time":1480},
			{"text":"这款","begin_time":1480,"end_time":1720},
			{"text":"保温","begin_time":1720,"end_time":2100},
			{"text":"杯","begin_time":2100,"end_time":2250,"punctuation":"，"},
			{"text":"容量","begin_time":2750,"end_time":3060},
			{"text":"5","begin_time":3060,"end_time":3193},
			{"text":"0","begin_time":3193,"end_time":3326},
			{"text":"0","begin_time":3326,"end_time":3460},
			{"text":"毫升","begin_time":3460,"end_time":4200,"punctuation":"。"}]}]}}`
	segments, err := decodeClipQianwenASR([]byte(raw), "application/json")
	if err != nil || len(segments) != 1 || len(segments[0].words) != 10 || shopClipNeedsPauses(segments) {
		t.Fatalf("snapshot timing missing: %+v %v", segments, err)
	}
	cues, err := shopClipTranscript(segments, 4200)
	want := []ShopClipCue{{0, 2250, "今天为大家介绍这款保温杯，"}, {2750, 4200, "容量500毫升。"}}
	if err != nil || !reflect.DeepEqual(cues, want) {
		t.Fatalf("split product spec %+v %v", cues, err)
	}
	segments[0].words = nil
	if !shopClipNeedsPauses(segments) {
		t.Fatal("missing sentence pause check")
	}
	segments[0].Text = "商品详情。"
	if shopClipNeedsPauses(segments) {
		t.Fatal("scanning a single phrase cannot add an internal boundary")
	}
}

func TestShopClipFFmpegPauseAlignment(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	wav := append(mimoWAVFixture()[:44], make([]byte, 32*9200)...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], 32000)
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(wav)-44))
	for _, span := range [][2]int{{0, 1900}, {2800, 5600}, {6500, 8400}} {
		for i := span[0] * 32; i < span[1]*32; i += 2 {
			binary.LittleEndian.PutUint16(wav[44+i:], 4096)
		}
	}
	path := filepath.Join(t.TempDir(), "speech.wav")
	if err := os.WriteFile(path, wav, 0600); err != nil {
		t.Fatal(err)
	}
	pauses, err := shopClipPauses(context.Background(), path, 9200)
	if err != nil || !reflect.DeepEqual(pauses, []shopClipPause{{1900, 2800}, {5600, 6500}, {8400, 9200}}) {
		t.Fatalf("detected %+v %v", pauses, err)
	}
	plan := ShopClipPlan{DurationMs: 9200}
	input := []timelineTranscriptionSegment{{StartMs: 240, EndMs: 9200, Text: shopClipSampleText}}
	if err := plan.setASRTranscript(input, pauses); err != nil {
		t.Fatal(err)
	}
	want := []ShopClipCue{{240, 1900, "欢迎使用智能剪辑，"}, {2800, 5600, "今天为大家介绍这款保温杯，"}, {6500, 8400, "它的容量是500毫升。"}}
	if !reflect.DeepEqual(plan.Transcript, want) {
		t.Fatalf("pause alignment %+v", plan.Transcript)
	}
	if err := plan.setASRTranscript(input, pauses[:1]); err != nil {
		t.Fatal(err)
	}
	if plan.Transcript[0].StartMs != 240 || plan.Transcript[len(plan.Transcript)-1].EndMs != 9200 {
		t.Fatalf("ambiguous silence shifted sentence %+v", plan.Transcript)
	}
}

func TestShopClipProductBoundaries(t *testing.T) {
	title, _ := shopClipFitText("保温杯 · 口播字幕实测", 61.2, 547.2)
	if title != "保温杯 ·\n口播字幕实测" {
		t.Fatalf("title should break at its separator: %q", title)
	}
	for _, term := range []string{"500毫升", "99.9元", "￥199.90", "316L", "USB3.0", "1.5kg", "2.5 千克", "ZYS-100", "春日限定系列", "Pro Max"} {
		text := "今天介绍这款" + term + "，出门携带很方便。"
		plan := ShopClipPlan{ASRHotwords: []string{"春日限定系列", "Pro Max"}, Transcript: []ShopClipCue{{0, 9000, text}}}
		cues, _, err := applyShopClipDirection(plan, shopClipDirectorResult{CaptionMaxChars: 8, Summary: "按原话编排"})
		if err != nil {
			t.Fatal(err)
		}
		kept := false
		var joined strings.Builder
		for _, cue := range cues {
			if strings.ContainsRune(shopClipStops, []rune(cue.Text)[0]) {
				t.Fatalf("punctuation at cue start: %+v", cues)
			}
			kept = kept || strings.Contains(cue.Text, term)
			joined.WriteString(cue.Text)
		}
		wrapped, _ := shopClipFitText(text, 28, 152, plan.ASRHotwords...)
		if !kept || joined.String() != text || !strings.Contains(wrapped, term) || strings.Contains(wrapped, "\n，") {
			t.Errorf("broken term %q: %+v / %q", term, cues, wrapped)
		}
	}
}
