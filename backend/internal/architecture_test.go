package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestArchitectureLayering enforces the backend dependency boundaries documented
// in AGENTS.md so layering shortcuts cannot silently creep back in:
//   - internal/handler must go through internal/service (never internal/app,
//     internal/repository, internal/database, or gorm.io/gorm).
//   - domain & infrastructure packages must never import internal/service or
//     internal/app.
//   - internal/model must stay pure and never import handler/service/app/repository.
func TestArchitectureLayering(t *testing.T) {
	const modulePrefix = "yingce/backend/internal/"

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		topPkg := strings.SplitN(rel, "/", 2)[0]
		if topPkg == rel {
			return nil
		}

		file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Errorf("parse imports of %s: %v", rel, parseErr)
			return nil
		}
		for _, spec := range file.Imports {
			imp := strings.Trim(spec.Path.Value, `"`)
			switch topPkg {
			case "handler":
				if imp == "gorm.io/gorm" ||
					imp == modulePrefix+"app" ||
					imp == modulePrefix+"repository" ||
					imp == modulePrefix+"database" {
					t.Errorf("layering violation: %s must not import %q (go through internal/service)", rel, imp)
				}
			case "model":
				if imp == modulePrefix+"handler" ||
					imp == modulePrefix+"service" ||
					imp == modulePrefix+"app" ||
					imp == modulePrefix+"repository" {
					t.Errorf("layering violation: %s must not import %q", rel, imp)
				}
			case "service", "app":
				// composition root & alias facade
			default:
				if imp == modulePrefix+"service" || imp == modulePrefix+"app" {
					t.Errorf("layering violation: domain package %s must not import %q", rel, imp)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
}
