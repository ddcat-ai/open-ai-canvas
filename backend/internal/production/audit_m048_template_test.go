package production

import "testing"

func TestAuditM048RenderAssetTemplateIsDeterministic(t *testing.T) {
	template := "{{style}}，{{character}}"
	values := map[string]string{
		"style":     "{{character}}",
		"character": "少年",
	}
	const want = "{{character}}，少年"
	for i := 0; i < 100; i++ {
		if got := renderAssetTemplate(template, values); got != want {
			t.Fatalf("renderAssetTemplate() = %q, want %q (iteration %d)", got, want, i)
		}
	}
}
