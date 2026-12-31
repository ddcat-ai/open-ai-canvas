package emailtpl

import (
	"bytes"
	"html/template"
	"testing"
)

// 版式模板只应依赖 html/template 内建函数；不应注册没有任何模板调用的
// 自定义函数（例如大小写转换），以免读者误以为布局依赖它。
func TestLayoutTemplateRegistersNoCustomFuncs(t *testing.T) {
	probe, err := layoutTemplate.Clone()
	if err != nil {
		t.Fatal(err)
	}
	unused := "upp" + "er"
	if _, err := probe.New("func-probe").Parse("{{" + unused + ` "x"}}`); err == nil {
		t.Fatalf("layoutTemplate still registers unused %q function", unused)
	}
}

func TestLayoutHTMLParsesWithBuiltinFuncsOnly(t *testing.T) {
	tpl, err := template.New("layout").Parse(layoutHTML)
	if err != nil {
		t.Fatalf("layoutHTML must parse without custom funcs: %v", err)
	}
	var out bytes.Buffer
	data := layoutData{Title: "T", Preheader: "P", Brand: "影策", Width: 560, FooterNote: "F"}
	if err := tpl.Execute(&out, data); err != nil {
		t.Fatalf("execute layout: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("影策")) {
		t.Fatal("rendered layout missing brand")
	}
}
