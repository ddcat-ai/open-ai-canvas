// Package assettable reads the asset workbook without inflating its media into
// memory. archive/zip handles ZIP64; only bounded XML metadata is decoded.
package assettable

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const MaxXMLBytes = 32 << 20
const MaxImageBytes = 20 << 20

type Image struct {
	Role  string `json:"role"`
	Cell  string `json:"cell"`
	Entry string `json:"entry"`
}

type Row struct {
	Key      string   `json:"key"`
	Sheet    string   `json:"sheet"`
	Row      int      `json:"row"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	State    string   `json:"state"`
	Aliases  []string `json:"aliases"`
	Voice    string   `json:"voice"`
	Images   []Image  `json:"images"`
	Errors   []string `json:"errors"`
}

type Workbook struct {
	Rows     []Row    `json:"rows"`
	Warnings []string `json:"warnings"`
}

type relation struct {
	ID     string `xml:"Id,attr"`
	Target string `xml:"Target,attr"`
	Mode   string `xml:"TargetMode,attr"`
}

type relationshipSet struct {
	Items []relation `xml:"Relationship"`
}

type richText struct {
	Text string `xml:"t"`
	Runs []struct {
		Text string `xml:"t"`
	} `xml:"r"`
}

func (r richText) String() string {
	text := r.Text
	for _, run := range r.Runs {
		text += run.Text
	}
	return text
}

type cell struct {
	Formula string   `xml:"f"`
	Ref     string   `xml:"r,attr"`
	Type    string   `xml:"t,attr"`
	Value   string   `xml:"v"`
	Inline  richText `xml:"is"`
}

type sheetRow struct {
	Number int    `xml:"r,attr"`
	Cells  []cell `xml:"c"`
}

type drawingAnchor struct {
	From struct {
		Row int `xml:"row"`
		Col int `xml:"col"`
	} `xml:"from"`
	Pic struct {
		Fill struct {
			Blip struct {
				Embed string `xml:"embed,attr"`
			} `xml:"blip"`
		} `xml:"blipFill"`
	} `xml:"pic"`
}

func files(reader *zip.Reader) (map[string]*zip.File, error) {
	if len(reader.File) > 40000 {
		return nil, fmt.Errorf("资产表文件条目过多")
	}
	entries := map[string]*zip.File{}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if path.Clean(file.Name) != file.Name || strings.HasPrefix(file.Name, "/") || strings.Contains(file.Name, "\\") || strings.HasPrefix(file.Name, "../") {
			return nil, fmt.Errorf("资产表包含无效路径")
		}
		if entries[file.Name] != nil {
			return nil, fmt.Errorf("资产表包含重复条目")
		}
		entries[file.Name] = file
	}
	return entries, nil
}

func decode(entries map[string]*zip.File, name string, target any) error {
	file := entries[name]
	if file == nil {
		return fmt.Errorf("资产表缺少 %s", name)
	}
	if file.UncompressedSize64 > MaxXMLBytes {
		return fmt.Errorf("资产表元数据超过 32 MB：%s", name)
	}
	r, err := file.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	if err := xml.NewDecoder(io.LimitReader(r, MaxXMLBytes+1)).Decode(target); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, io.LimitReader(r, MaxXMLBytes+1))
	return err
}

func rels(entries map[string]*zip.File, part string) (map[string]string, error) {
	name := path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
	result := map[string]string{}
	if entries[name] == nil {
		return result, nil
	}
	var values relationshipSet
	if err := decode(entries, name, &values); err != nil {
		return nil, err
	}
	for _, value := range values.Items {
		if value.Mode == "External" {
			continue
		}
		target := path.Clean(path.Join(path.Dir(part), value.Target))
		if strings.HasPrefix(value.Target, "/") {
			target = strings.TrimPrefix(path.Clean(value.Target), "/")
		}
		if strings.Contains(value.Target, ":") || strings.Contains(value.Target, "\\") || strings.HasPrefix(target, "../") || result[value.ID] != "" {
			return nil, fmt.Errorf("资产表关系无效")
		}
		result[value.ID] = target
	}
	return result, nil
}

func column(ref string) string {
	for i, c := range ref {
		if c >= '0' && c <= '9' {
			return ref[:i]
		}
	}
	return ""
}

func coordinate(col, row int) string {
	result := ""
	for col++; col > 0; col = (col - 1) / 26 {
		result = string(rune('A'+(col-1)%26)) + result
	}
	return result + strconv.Itoa(row+1)
}

func imageType(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".avif", ".bmp":
		return true
	}
	return false
}

// Parse 解析标准资产表工作簿（支持浮动图与 WPS DISPIMG 单元格嵌图），只读取有界 XML 元数据。
func Parse(reader *zip.Reader) (Workbook, error) {
	output := Workbook{Rows: []Row{}, Warnings: []string{}}
	entries, err := files(reader)
	if err != nil {
		return output, err
	}
	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decode(entries, "xl/workbook.xml", &book); err != nil {
		return output, err
	}
	links, err := rels(entries, "xl/workbook.xml")
	if err != nil {
		return output, err
	}
	var shared struct {
		Items []richText `xml:"si"`
	}
	cellImages := map[string]string{}
	if entries["xl/cellimages.xml"] != nil {
		var embedded struct {
			Items []struct {
				Pic struct {
					Name struct {
						Props struct {
							Name string `xml:"name,attr"`
						} `xml:"cNvPr"`
					} `xml:"nvPicPr"`
					Fill struct {
						Blip struct {
							ID string `xml:"embed,attr"`
						} `xml:"blip"`
					} `xml:"blipFill"`
				} `xml:"pic"`
			} `xml:"cellImage"`
		}
		if err := decode(entries, "xl/cellimages.xml", &embedded); err != nil {
			return output, err
		}
		imageLinks, err := rels(entries, "xl/cellimages.xml")
		if err != nil {
			return output, err
		}
		for _, item := range embedded.Items {
			if item.Pic.Name.Props.Name != "" {
				cellImages[item.Pic.Name.Props.Name] = imageLinks[item.Pic.Fill.Blip.ID]
			}
		}
	}
	imageFormula := regexp.MustCompile(`(?i)DISPIMG\("([^"]+)"`)
	seenSheets := map[string]bool{}
	if entries["xl/sharedStrings.xml"] != nil {
		if err := decode(entries, "xl/sharedStrings.xml", &shared); err != nil {
			return output, err
		}
	}
	for _, meta := range book.Sheets {
		if seenSheets[meta.Name] {
			return output, fmt.Errorf("资产表工作表名称重复")
		}
		seenSheets[meta.Name] = true
		part := links[meta.ID]
		var sheet struct {
			Rows     []sheetRow `xml:"sheetData>row"`
			Drawings []struct {
				ID string `xml:"id,attr"`
			} `xml:"drawing"`
		}
		if err := decode(entries, part, &sheet); err != nil {
			return output, err
		}
		if len(sheet.Rows) > 10001 {
			return output, fmt.Errorf("每张工作表最多 10000 行资产")
		}
		imageByCell := map[string][]Image{}
		sheetLinks, err := rels(entries, part)
		if err != nil {
			return output, err
		}
		for _, draw := range sheet.Drawings {
			drawingPart := sheetLinks[draw.ID]
			var drawing struct {
				Two []drawingAnchor `xml:"twoCellAnchor"`
				One []drawingAnchor `xml:"oneCellAnchor"`
			}
			if err := decode(entries, drawingPart, &drawing); err != nil {
				return output, err
			}
			drawingLinks, err := rels(entries, drawingPart)
			if err != nil {
				return output, err
			}
			for _, anchor := range append(drawing.Two, drawing.One...) {
				if anchor.From.Col < 0 || anchor.From.Col >= 256 || anchor.From.Row < 1 || anchor.From.Row >= 10000 {
					return output, fmt.Errorf("%s 的图片位置越界或位于表头", meta.Name)
				}
				ref := coordinate(anchor.From.Col, anchor.From.Row)
				entry := drawingLinks[anchor.Pic.Fill.Blip.Embed]
				imageByCell[ref] = append(imageByCell[ref], Image{Role: "primary", Cell: ref, Entry: entry})
			}
		}
		headers := map[string]string{}
		seenRows := map[int]bool{}
		for _, sourceRow := range sheet.Rows {
			if sourceRow.Number < 1 || sourceRow.Number > 10000 || seenRows[sourceRow.Number] {
				return output, fmt.Errorf("资产表行号无效或重复")
			}
			seenRows[sourceRow.Number] = true
			values := map[string]string{}
			for _, cell := range sourceRow.Cells {
				col := column(cell.Ref)
				if col == "" || cell.Ref != col+strconv.Itoa(sourceRow.Number) {
					return output, fmt.Errorf("资产表单元格位置无效")
				}
				if _, exists := values[column(cell.Ref)]; exists {
					return output, fmt.Errorf("资产表单元格重复")
				}
				if match := imageFormula.FindStringSubmatch(cell.Formula); len(match) > 1 {
					imageByCell[cell.Ref] = append(imageByCell[cell.Ref], Image{Role: "primary", Cell: cell.Ref, Entry: cellImages[match[1]]})
				}
				text := cell.Value
				if cell.Type == "inlineStr" {
					text = cell.Inline.String()
				}
				if cell.Type == "s" {
					i, e := strconv.Atoi(cell.Value)
					if e != nil || i < 0 || i >= len(shared.Items) {
						return output, fmt.Errorf("共享文本索引无效")
					}
					text = shared.Items[i].String()
				}
				values[column(cell.Ref)] = strings.TrimSpace(text)
			}
			if sourceRow.Number == 1 {
				for col, value := range values {
					if value != "" && headers[value] != "" {
						return output, fmt.Errorf("%s 表头重复：%s", meta.Name, value)
					}
					headers[value] = col
				}
				for _, required := range []string{"名称", "类型", "形态", "图片"} {
					if headers[required] == "" {
						return output, fmt.Errorf("%s 缺少标准表头：%s", meta.Name, required)
					}
				}
				continue
			}
			get := func(name string) string { return values[headers[name]] }
			row := Row{
				Key:     fmt.Sprintf("%s:%d:0", meta.Name, sourceRow.Number),
				Sheet:   meta.Name,
				Row:     sourceRow.Number,
				Name:    get("名称"),
				State:   get("形态"),
				Voice:   get("声音"),
				Aliases: []string{},
				Images:  []Image{},
				Errors:  []string{},
			}
			imageCell := headers["图片"] + strconv.Itoa(sourceRow.Number)
			row.Images = append(row.Images, imageByCell[imageCell]...)
			delete(imageByCell, imageCell)
			if row.Name == "" && len(row.Images) == 0 && get("图片") == "" {
				continue
			}
			switch get("类型") {
			case "角色":
				row.Category = "character"
			case "道具":
				row.Category = "prop"
			case "场景":
				row.Category = "environment"
			default:
				row.Errors = append(row.Errors, "类型须选择角色、道具或场景")
			}
			for _, alias := range strings.FieldsFunc(get("别名"), func(r rune) bool { return r == ';' || r == '；' || r == '\n' }) {
				if value := strings.TrimSpace(alias); value != "" {
					row.Aliases = append(row.Aliases, value)
				}
			}
			if row.Name == "" || row.State == "" {
				row.Errors = append(row.Errors, "名称与形态必填")
			}
			if len([]rune(row.Name+" · "+row.State)) > 240 || len(row.Aliases) > 40 || len([]rune(row.Voice)) > 240 {
				row.Errors = append(row.Errors, "名称与形态合计最多240字、别名最多40项、声音文件名最多240字")
			}
			if len(row.Images) != 1 {
				row.Errors = append(row.Errors, "每行须在图片列嵌入一张图片；未识别的图片公式请转为浮动图片后重试")
			}
			if row.Voice != "" && row.Category != "character" {
				row.Errors = append(row.Errors, "只有角色可以绑定声音")
			}
			for _, image := range row.Images {
				f := entries[image.Entry]
				if f == nil || !imageType(image.Entry) || f.UncompressedSize64 > MaxImageBytes {
					row.Errors = append(row.Errors, "图片缺失、格式不支持或超过20 MB")
				}
			}
			output.Rows = append(output.Rows, row)
			if len(output.Rows) > 10000 {
				return output, fmt.Errorf("资产表最多10000行")
			}
		}
		if len(imageByCell) != 0 {
			return output, fmt.Errorf("%s 存在未放入资产行图片列的图片，请使用标准模板整理后重试", meta.Name)
		}
	}
	if len(output.Rows) == 0 {
		return output, fmt.Errorf("资产表没有资产行")
	}
	return output, nil
}

func OpenImage(reader *zip.Reader, entry string) (io.ReadCloser, int64, error) {
	for _, file := range reader.File {
		if file.Name == entry && imageType(entry) && file.UncompressedSize64 <= MaxImageBytes {
			body, err := file.Open()
			return body, int64(file.UncompressedSize64), err
		}
	}
	return nil, 0, fmt.Errorf("图片条目不存在或超过20 MB")
}
