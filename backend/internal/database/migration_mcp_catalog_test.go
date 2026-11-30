package database_test

import (
	"net/http"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/integrations/mcp"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestFreshMCPMigrationPublishesCreativeMarketTemplates(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpintegration.New(repository.New(db), nil, nil, nil).Catalog(false)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id, url, header, headerValue, parameter string
		required                                bool
	}{
		{"builtin-github", "https://api.githubcopilot.com/mcp/", "Authorization", "Bearer {{token}}", "token", true},
		{"builtin-feishu", "", "Authorization", "Bearer {{token}}", "token", false},
		{"builtin-exa", "https://mcp.exa.ai/mcp", "x-api-key", "{{apiKey}}", "apiKey", false},
		{id: "builtin-va-collections", url: "https://mcp.vam.ac.uk/mcp"},
		{"builtin-brollvia", "https://brollvia.com/mcp", "Authorization", "Bearer {{token}}", "token", true},
		{"builtin-mapbox", "https://mcp.mapbox.com/mcp", "Authorization", "Bearer {{token}}", "token", true},
	}
	if len(catalog) != len(cases) {
		t.Fatalf("public catalog has %d templates; want %d", len(catalog), len(cases))
	}
	byID := make(map[string]mcpintegration.TemplateView, len(catalog))
	for _, item := range catalog {
		byID[item.ID] = item
	}
	for _, want := range cases {
		t.Run(want.id, func(t *testing.T) {
			item, ok := byID[want.id]
			if !ok || !item.Published || item.Name == "" || item.Transport != "streamable_http" || item.ServerURL != want.url {
				t.Fatalf("public template missing or invalid: name=%q transport=%q url=%q", item.Name, item.Transport, item.ServerURL)
			}
			if want.parameter == "" {
				if len(item.Headers) != 0 || len(item.Parameters) != 0 {
					t.Fatal("anonymous template must not declare headers or parameters")
				}
				return
			}
			headers := http.Header{}
			for name, value := range item.Headers {
				headers.Set(name, value)
			}
			if len(item.Headers) != 1 || headers.Get(want.header) != want.headerValue || len(item.Parameters) != 1 {
				t.Fatal("template does not expose the expected credential header and parameter")
			}
			secret := item.Parameters[0]
			if secret.Name != want.parameter || secret.Type != "secret" || secret.Required != want.required || secret.DefaultValue != "" {
				t.Fatal("invalid secret parameter name, type, requirement or default")
			}
		})
	}
	var installed int64
	if err := db.Model(&model.MCPConnection{}).Count(&installed).Error; err != nil || installed != 0 {
		t.Fatalf("seeding templates created installed connections: count=%d err=%v", installed, err)
	}
}
