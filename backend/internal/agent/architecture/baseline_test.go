package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The S0 boundary ticket (01-01) owns the domain-import gate and the domain
// registry. Every test here must keep the TestAgent prefix: the ticket verify
// runs `go test -run TestAgent` and would report "no tests to run" otherwise.

func TestAgentDomainImportGateRejectsViolations(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/foo/foo.go": `package foo
import (
	_ "yingce/backend/internal/app"
	_ "yingce/backend/internal/service"
)
`,
		// application is a different package: the suffix boundary must not flag it.
		"internal/application/x.go": `package application
import _ "yingce/backend/internal/kernel"
`,
		// app itself is a legal consumer.
		"internal/app/app.go": `package app
import _ "yingce/backend/internal/service"
`,
		// handler is a legal consumer.
		"internal/handler/h.go": `package handler
import _ "yingce/backend/internal/app"
`,
		// test files are out of scope.
		"internal/foo/ok_test.go": `package foo
import _ "yingce/backend/internal/app"
`,
	})
	findings, err := CheckDomainImports(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || !hasRule(findings, "domain_import") {
		t.Fatalf("want exactly the two domain_import findings, got: %+v", findings)
	}
	for _, f := range findings {
		if !strings.HasPrefix(f.ID, "internal/foo/foo.go:domain_import:") {
			t.Fatalf("finding must point at the offending file, got %q", f.ID)
		}
	}
}

func TestAgentDomainImportBaselineRatchet(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/foo/foo.go": `package foo
import _ "yingce/backend/internal/app"
`,
	})
	id := "internal/foo/foo.go:domain_import:yingce/backend/internal/app"

	// An exact allowance hides the finding.
	baseline := Baseline{Version: 1, Allowances: []Allowance{{ID: id, Max: 1, Reason: "legacy bridge, pending ticket"}}}
	if findings, err := CheckDomainImports(root, baseline); err != nil || len(findings) != 0 {
		t.Fatalf("covered violation should pass: %+v (%v)", findings, err)
	}

	// A raised allowance must trigger the stale baseline ratchet.
	grown := Baseline{Version: 1, Allowances: []Allowance{{ID: id, Max: 2, Reason: "legacy bridge, pending ticket"}}}
	findings, err := CheckDomainImports(root, grown)
	if err != nil || !hasRule(findings, "stale_baseline") {
		t.Fatalf("raising an allowance must trigger stale_baseline: %+v (%v)", findings, err)
	}

	// A leftover domain_import allowance whose id matches no finding fires
	// stale_baseline: resolved imports must drop out of the baseline.
	leftover := Baseline{Version: 1, Allowances: []Allowance{{
		ID:     "internal/ghost/ghost.go:domain_import:yingce/backend/internal/app",
		Max:    1,
		Reason: "resolved import still registered",
	}}}
	findings, err = CheckDomainImports(root, leftover)
	if err != nil || !hasRule(findings, "stale_baseline") {
		t.Fatalf("leftover domain_import allowance must trigger stale_baseline: %+v (%v)", findings, err)
	}

	// Allowances of other rule families never reach this gate: the shared
	// baseline.json carries untyped_protocol_map rows that must not turn into
	// stale_baseline noise here. The fixture violation itself still fires.
	other := Baseline{Version: 1, Allowances: []Allowance{{ID: "internal/agent/runtime/runtime.go:signature:Run", Max: 1, Reason: "existing DTO"}}}
	findings, err = CheckDomainImports(root, other)
	if err != nil || len(findings) != 1 || !hasRule(findings, "domain_import") || hasRule(findings, "stale_baseline") {
		t.Fatalf("foreign-family allowance must be ignored, violation must fire: %+v (%v)", findings, err)
	}
}

func TestAgentDomainRegistryValidation(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/foo/foo.go":       "package foo\n",
		"internal/agent/inner/a.go": "package inner\n",
	})
	entries := []DomainEntry{
		{Domain: "示例域", Package: "internal/foo", Kind: DomainKindCore, Evidence: "D-09"},
		{Domain: "容器子域", Package: "internal/agent/inner", Kind: DomainKindLeaf, Evidence: "D-09"},
	}
	if findings, err := CheckDomainRegistry(root, entries); err != nil || len(findings) != 0 {
		t.Fatalf("valid registry must be clean: %+v (%v)", findings, err)
	}

	// A package without direct .go files fails existence and leaves its
	// top-level directory uncovered.
	emptyRoot := testBackend(t, map[string]string{
		"internal/foo/foo.go":      "package foo\n",
		"internal/empty/README.md": "# no go files here\n",
	})
	bad := []DomainEntry{{Domain: "空壳", Package: "internal/empty", Kind: DomainKindLeaf, Evidence: "D-09"}}
	findings, err := CheckDomainRegistry(emptyRoot, bad)
	// internal/empty fails existence; internal/empty and internal/foo both go uncovered.
	if err != nil || len(findings) != 3 || !hasRule(findings, "domain_registry") {
		t.Fatalf("existence failure plus two uncovered dirs: %+v (%v)", findings, err)
	}

	// A package escaping internal/ fails the containment rule.
	out := []DomainEntry{{Domain: "越界", Package: "internal/../x", Kind: DomainKindLeaf, Evidence: "D-09"}}
	findings, err = CheckDomainRegistry(root, out)
	if err != nil || !hasRule(findings, "domain_registry") {
		t.Fatalf("package outside internal must fail: %+v (%v)", findings, err)
	}

	// Decoding rejects unknown kinds, missing fields, duplicates and empties.
	for _, body := range []string{
		`{"domains":[{"domain":"a","package":"internal/foo","kind":"mystery","evidence":"x"}]}`,
		`{"domains":[{"domain":"a","package":"","kind":"core","evidence":"x"}]}`,
		`{"domains":[{"domain":"a","package":"internal/foo","kind":"core","evidence":"x"},{"domain":"a","package":"internal/foo","kind":"core","evidence":"x"}]}`,
		`{"domains":[]}`,
		`{"no_domains_key":true}`,
	} {
		if _, err := DecodeDomainEntries([]byte(body)); err == nil {
			t.Errorf("invalid registry accepted: %s", body)
		}
	}
}

func TestAgentWorkspaceBoundary(t *testing.T) {
	body, err := os.ReadFile("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := DecodeBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := DecodeDomainEntries(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 30 {
		t.Fatalf("domain registry must cover 30+ domains, got %d", len(entries))
	}
	kinds := map[string]bool{}
	for _, entry := range entries {
		if !knownDomainKind(entry.Kind) {
			t.Fatalf("unknown kind %q", entry.Kind)
		}
		kinds[entry.Kind] = true
		if entry.Package == "internal/agent" || entry.Package == "internal/integrations" {
			t.Fatalf("container directory %q has no direct .go files; register a child package", entry.Package)
		}
	}
	if !kinds[DomainKindCore] || !kinds[DomainKindAspect] || !kinds[DomainKindPluggable] || !kinds[DomainKindLeaf] || !kinds[DomainKindInterfaceFirst] {
		t.Fatalf("all five kinds must be present: %+v", kinds)
	}

	root := filepath.Join("..", "..", "..")
	importFindings, err := CheckDomainImports(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(importFindings) != 0 {
		t.Fatal("domain import check failed:\n" + FormatFindings(importFindings))
	}
	registryFindings, err := CheckDomainRegistry(root, entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(registryFindings) != 0 {
		t.Fatal("domain registry check failed:\n" + FormatFindings(registryFindings))
	}
	if findings, err := Check(root, baseline); err != nil || len(findings) != 0 {
		t.Fatalf("existing architecture check regressed: %+v (%v)", findings, err)
	}
}
