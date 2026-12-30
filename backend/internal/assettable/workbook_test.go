package assettable

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, entries map[string][]byte) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func TestParseFloatingAndDISPIMGWorkbook(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	reader := buildTestZip(t, map[string][]byte{
		"xl/workbook.xml":            []byte(`<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="设定表" sheetId="1" r:id="rId1"/></sheets></workbook>`),
		"xl/_rels/workbook.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`),
		"xl/worksheets/sheet1.xml": []byte(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheetData>
			<row r="1"><c r="A1" t="inlineStr"><is><t>名称</t></is></c><c r="B1" t="inlineStr"><is><t>类型</t></is></c><c r="C1" t="inlineStr"><is><t>形态</t></is></c><c r="D1" t="inlineStr"><is><t>别名</t></is></c><c r="E1" t="inlineStr"><is><t>图片</t></is></c></row>
			<row r="2"><c r="A2" t="inlineStr"><is><t>林青</t></is></c><c r="B2" t="inlineStr"><is><t>角色</t></is></c><c r="C2" t="inlineStr"><is><t>黑衣短发</t></is></c><c r="D2" t="inlineStr"><is><t>青姐；小青</t></is></c><c r="E2"/></row>
			<row r="3"><c r="A3" t="inlineStr"><is><t>旧城天台</t></is></c><c r="B3" t="inlineStr"><is><t>场景</t></is></c><c r="C3" t="inlineStr"><is><t>雨夜霓虹</t></is></c><c r="D3" t="inlineStr"><is><t></t></is></c><c r="E3"><f>DISPIMG("ID_SCENE_1",1)</f></c></row>
		</sheetData><drawing r:id="rIdDraw"/></worksheet>`),
		"xl/worksheets/_rels/sheet1.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdDraw" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/drawing" Target="../drawings/drawing1.xml"/></Relationships>`),
		"xl/drawings/drawing1.xml":            []byte(`<?xml version="1.0"?><xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><xdr:twoCellAnchor><xdr:from><xdr:col>4</xdr:col><xdr:row>1</xdr:row></xdr:from><xdr:pic><xdr:blipFill><a:blip r:embed="rIdImg1"/></xdr:blipFill></xdr:pic></xdr:twoCellAnchor></xdr:wsDr>`),
		"xl/drawings/_rels/drawing1.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdImg1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/hero.png"/></Relationships>`),
		"xl/cellimages.xml":                   []byte(`<?xml version="1.0"?><etc:cellImages xmlns:etc="http://www.wps.cn/officeDocument/2017/etCustomData" xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><etc:cellImage><xdr:pic><xdr:nvPicPr><xdr:cNvPr id="1" name="ID_SCENE_1"/></xdr:nvPicPr><xdr:blipFill><a:blip r:embed="rIdCell1"/></xdr:blipFill></xdr:pic></etc:cellImage></etc:cellImages>`),
		"xl/_rels/cellimages.xml.rels":        []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdCell1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/scene.png"/></Relationships>`),
		"xl/media/hero.png":                   pngBytes,
		"xl/media/scene.png":                  pngBytes,
	})

	wb, err := Parse(reader)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(wb.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(wb.Rows))
	}
	if wb.Rows[0].Name != "林青" || wb.Rows[0].Category != "character" || len(wb.Rows[0].Aliases) != 2 || len(wb.Rows[0].Errors) != 0 {
		t.Fatalf("row[0] = %+v", wb.Rows[0])
	}
	if wb.Rows[1].Name != "旧城天台" || wb.Rows[1].Category != "environment" || len(wb.Rows[1].Images) != 1 || wb.Rows[1].Images[0].Entry != "xl/media/scene.png" || len(wb.Rows[1].Errors) != 0 {
		t.Fatalf("row[1] = %+v", wb.Rows[1])
	}

	rc, size, err := OpenImage(reader, wb.Rows[0].Images[0].Entry)
	if err != nil {
		t.Fatalf("OpenImage failed: %v", err)
	}
	defer rc.Close()
	got, _ := io.ReadAll(rc)
	if size != int64(len(pngBytes)) || !bytes.Equal(got, pngBytes) {
		t.Fatalf("OpenImage returned size=%d len=%d", size, len(got))
	}
}

func TestParseRejectsPathTraversalAndMissingHeaders(t *testing.T) {
	traversal := buildTestZip(t, map[string][]byte{
		"../evil.xml": []byte("<x/>"),
	})
	if _, err := Parse(traversal); err == nil || !strings.Contains(err.Error(), "无效路径") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}

	missingHeader := buildTestZip(t, map[string][]byte{
		"xl/workbook.xml":            []byte(`<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`),
		"xl/_rels/workbook.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`),
		"xl/worksheets/sheet1.xml":   []byte(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>名称</t></is></c></row></sheetData></worksheet>`),
	})
	if _, err := Parse(missingHeader); err == nil || !strings.Contains(err.Error(), "缺少标准表头") {
		t.Fatalf("expected missing header error, got %v", err)
	}
}
