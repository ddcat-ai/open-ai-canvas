package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 爆款策划的「字体与排版」：脚本按产品调性给出字体、主色/强调色和每镜花字，
// 文字一律在后期用 ASS 叠加——视频模型直接写中文常出现乱码和错字，所以模型画面里不生成文字。

// viralDirectorDesignVersion 起的导演版本要求脚本带开场出现方式、剪辑方式与字体排版方案。
const viralDirectorDesignVersion = "2026-11-11"

const viralOverlayMaxRunes = 12

type ViralTextDesign struct {
	Font    string `json:"font"`
	Primary string `json:"primary"`
	Accent  string `json:"accent"`
	Layout  string `json:"layout"`
	Reason  string `json:"reason"`
}

type ViralOverlayCue struct {
	StartMs  int64  `json:"startMs"`
	EndMs    int64  `json:"endMs"`
	Text     string `json:"text"`
	Kind     string `json:"kind"`
	Position string `json:"position"`
}

type viralFontFace struct {
	family string
	bold   int
	files  []string
	serif  bool
}

var viralFontDirs = []string{
	filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "noto"),
	filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "noto-cjk"),
	filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "truetype", "noto"),
}

// 每种字体按优先级列出字形文件：缺少加装的字重时退到同一字族的常规/粗体，不让合成失败。
var viralTextFonts = map[string][]viralFontFace{
	"sans-black":  {{"Noto Sans CJK SC Black", 0, []string{"NotoSansCJK-Black.ttc"}, false}, {"Noto Sans CJK SC", -1, []string{"NotoSansCJK-Bold.ttc"}, false}},
	"sans-bold":   {{"Noto Sans CJK SC", -1, []string{"NotoSansCJK-Bold.ttc", "NotoSansCJK-Regular.ttc"}, false}},
	"sans-light":  {{"Noto Sans CJK SC Light", 0, []string{"NotoSansCJK-Light.ttc"}, false}, {"Noto Sans CJK SC", 0, []string{"NotoSansCJK-Regular.ttc"}, false}},
	"serif-black": {{"Noto Serif CJK SC Black", 0, []string{"NotoSerifCJK-Black.ttc"}, true}, {"Noto Serif CJK SC", -1, []string{"NotoSerifCJK-Bold.ttc"}, true}},
	"serif-bold":  {{"Noto Serif CJK SC", -1, []string{"NotoSerifCJK-Bold.ttc", "NotoSerifCJK-Regular.ttc"}, true}},
	"serif-light": {{"Noto Serif CJK SC Light", 0, []string{"NotoSerifCJK-Light.ttc"}, true}, {"Noto Serif CJK SC", 0, []string{"NotoSerifCJK-Regular.ttc"}, true}},
}

func viralValidTextFont(font string) bool {
	_, ok := viralTextFonts[font]
	return ok
}

func viralValidOverlayPosition(position string) bool {
	switch position {
	case "top", "center", "upper-left", "upper-right":
		return true
	}
	return false
}

var viralHexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func normalizeViralTextDesign(in *ViralTextDesign) *ViralTextDesign {
	if in == nil {
		return nil
	}
	out := ViralTextDesign{
		Font: strings.TrimSpace(in.Font), Primary: strings.ToUpper(strings.TrimSpace(in.Primary)), Accent: strings.ToUpper(strings.TrimSpace(in.Accent)),
		Layout: videoReplicationClipRunes(strings.TrimSpace(in.Layout), 300), Reason: videoReplicationClipRunes(strings.TrimSpace(in.Reason), 300),
	}
	if !viralValidTextFont(out.Font) {
		out.Font = "sans-bold"
	}
	if !viralHexColor.MatchString(out.Primary) {
		out.Primary = "#FFFFFF"
	}
	if !viralHexColor.MatchString(out.Accent) {
		out.Accent = "#FFD400"
	}
	return &out
}

// normalizeViralOverlay 只保留短花字：去掉素材/音色引用和换行，最多 12 个字，位置不合法时按镜头位置给默认值。
func normalizeViralOverlay(shot *ViralScriptShot, first bool) {
	text := viralVoiceLabel.ReplaceAllString(shot.Overlay, "")
	text = viralImageMention.ReplaceAllString(text, "")
	text = strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ", "“", "", "”", "", "\"", "").Replace(text)), " ")
	shot.Overlay = videoReplicationClipRunes(strings.TrimSpace(text), viralOverlayMaxRunes)
	shot.OverlayPosition = strings.TrimSpace(shot.OverlayPosition)
	if shot.Overlay == "" {
		shot.OverlayPosition = ""
		return
	}
	if !viralValidOverlayPosition(shot.OverlayPosition) {
		shot.OverlayPosition = map[bool]string{true: "center", false: "top"}[first]
	}
}

func viralOverlayCues(shots []ViralScriptShot) []ViralOverlayCue {
	cues := []ViralOverlayCue{}
	for i, shot := range shots {
		text := strings.TrimSpace(shot.Overlay)
		if text == "" || shot.End <= shot.Start {
			continue
		}
		kind := "point"
		if shot.Start == 0 {
			kind = "hook"
		} else if i == len(shots)-1 {
			kind = "cta"
		}
		start, end := int64(shot.Start*1000)+120, int64(shot.End*1000)-80
		if kind == "hook" {
			start = 0
		}
		if end-start < 500 {
			continue
		}
		position := shot.OverlayPosition
		if !viralValidOverlayPosition(position) {
			position = "top"
		}
		cues = append(cues, ViralOverlayCue{StartMs: start, EndMs: end, Text: videoReplicationClipRunes(text, viralOverlayMaxRunes), Kind: kind, Position: position})
	}
	return cues
}

func viralFontFileExists(name string) bool {
	for _, dir := range viralFontDirs {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Size() > 0 {
			return true
		}
	}
	return false
}

// viralTextFace 解析设计字体实际可用的字形；全部缺失时退到旧的黑体/宋体探测（含本机开发字体）。
func viralTextFace(font string) (string, int, error) {
	faces, ok := viralTextFonts[font]
	if !ok {
		faces = viralTextFonts["sans-bold"]
	}
	for _, face := range faces {
		for _, file := range face.files {
			if viralFontFileExists(file) {
				return face.family, face.bold, nil
			}
		}
	}
	base := map[bool]string{true: "serif", false: "sans"}[faces[0].serif]
	family, err := viralCaptionFamily(base, "clean")
	if err != nil {
		return "", 0, err
	}
	return family, map[bool]int{true: 0, false: -1}[strings.HasSuffix(font, "light")], nil
}

// viralSubtitleFont 选字幕字体：用户明确选黑体/宋体时照用户；跟随产品时用脚本字体，但字幕不用最粗字重以免糊成一团。
func viralSubtitleFont(plan *ViralCaptionPlan) string {
	switch plan.Font {
	case "sans":
		return "sans-bold"
	case "serif":
		return "serif-bold"
	}
	if plan.Design != nil && viralValidTextFont(plan.Design.Font) {
		return strings.Replace(plan.Design.Font, "-black", "-bold", 1)
	}
	if plan.Style == "editorial" {
		return "serif-light"
	}
	return "sans-bold"
}

// viralSubtitleStyle 把「跟随产品」翻译成字幕字号/描边档位。
func viralSubtitleStyle(plan *ViralCaptionPlan) string {
	if plan.Style != "" && plan.Style != "auto" {
		return plan.Style
	}
	if plan.Design != nil {
		switch {
		case plan.Design.Font == "sans-black" || plan.Design.Font == "serif-black":
			return "bold"
		case strings.HasSuffix(plan.Design.Font, "light"):
			return "editorial"
		}
	}
	return "clean"
}

// assColor 把 #RRGGBB 转成 ASS 的 &HAABBGGRR。
func assColor(hex string, alpha int) string {
	r, g, b := viralRGB(hex)
	return fmt.Sprintf("&H%02X%02X%02X%02X", alpha, b, g, r)
}

func viralRGB(hex string) (int64, int64, int64) {
	if !viralHexColor.MatchString(hex) {
		return 255, 255, 255
	}
	r, _ := strconv.ParseInt(hex[1:3], 16, 64)
	g, _ := strconv.ParseInt(hex[3:5], 16, 64)
	b, _ := strconv.ParseInt(hex[5:7], 16, 64)
	return r, g, b
}

func viralLuminance(hex string) float64 {
	r, g, b := viralRGB(hex)
	channel := func(v int64) float64 {
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}

func viralContrast(a, b string) float64 {
	la, lb := viralLuminance(a), viralLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// viralReadableOn 在底色上取可读的文字色：设计主色对比度不足时退到黑或白。
func viralReadableOn(text, background string) string {
	if viralContrast(text, background) >= 3 {
		return text
	}
	if viralContrast("#111111", background) >= viralContrast("#FFFFFF", background) {
		return "#111111"
	}
	return "#FFFFFF"
}

func viralOverlayAlignment(position string) int {
	switch position {
	case "center":
		return 5
	case "upper-left":
		return 7
	case "upper-right":
		return 9
	}
	return 8
}

// viralOverlayStyles 生成开场标题、卖点标签、结尾引导三种样式行。字号按画面宽度和最长花字收紧，保证一行放得下。
func viralOverlayStyles(design *ViralTextDesign, overlays []ViralOverlayCue, width, height int) (string, error) {
	if len(overlays) == 0 {
		return "", nil
	}
	if design == nil {
		design = normalizeViralTextDesign(&ViralTextDesign{})
	}
	family, bold, err := viralTextFace(design.Font)
	if err != nil {
		return "", err
	}
	longest := map[string]int{}
	for _, cue := range overlays {
		longest[cue.Kind] = max(longest[cue.Kind], utf8.RuneCountInString(cue.Text))
	}
	fit := func(kind string, base int) int {
		runes := max(longest[kind], 4)
		return max(28, min(base, int(float64(width)*0.82/float64(runes))))
	}
	side, top := max(40, width/18), max(90, height/8)
	hookOutline := "#111111"
	if viralContrast(design.Primary, design.Accent) >= 3 {
		hookOutline = design.Accent
	}
	boxText := viralReadableOn(design.Primary, design.Accent)
	var out strings.Builder
	// 开场标题：大字 + 描边 + 投影，靠字体和主色传达产品气质。
	fmt.Fprintf(&out, "Style: Hook,%s,%d,%s,%s,%s,&H78000000,%d,0,1,%d,3,8,%d,%d,%d,1\n", family, fit("hook", max(48, height/12)), assColor(design.Primary, 0), assColor(design.Primary, 0), assColor(hookOutline, 0), bold, max(3, height/320), side, side, top)
	// 卖点标签与结尾引导：强调色底块，文字自动取可读色。
	fmt.Fprintf(&out, "Style: Point,%s,%d,%s,%s,%s,&H64000000,%d,0,3,%d,0,8,%d,%d,%d,1\n", family, fit("point", max(32, height/24)), assColor(boxText, 0), assColor(boxText, 0), assColor(design.Accent, 16), bold, max(8, height/110), side, side, top)
	fmt.Fprintf(&out, "Style: Cta,%s,%d,%s,%s,%s,&H64000000,%d,0,3,%d,0,8,%d,%d,%d,1\n", family, fit("cta", max(36, height/20)), assColor(boxText, 0), assColor(boxText, 0), assColor(design.Accent, 0), bold, max(10, height/96), side, side, top)
	return out.String(), nil
}

// viralOverlayEvent：开场标题弹出放大回落，卖点标签横向展开，结尾引导弹出；都带淡入淡出。
func viralOverlayEvent(cue ViralOverlayCue) string {
	style, effect := "Point", `\fad(160,160)\fscx70\t(0,180,\fscx104)\t(180,260,\fscx100)`
	switch cue.Kind {
	case "hook":
		style, effect = "Hook", `\fad(80,200)\fscx55\fscy55\t(0,200,\fscx110\fscy110)\t(200,320,\fscx100\fscy100)`
	case "cta":
		style, effect = "Cta", `\fad(120,0)\fscx60\fscy60\t(0,220,\fscx108\fscy108)\t(220,340,\fscx100\fscy100)`
	}
	return fmt.Sprintf("Dialogue: 1,%s,%s,%s,,0,0,0,,{\\an%d%s}%s\n", viralASSTime(cue.StartMs), viralASSTime(cue.EndMs), style, viralOverlayAlignment(cue.Position), effect, escapeViralASS(cue.Text))
}
