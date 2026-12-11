package architecture

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func (s *scanner) functionFindings(src *source, fn *ast.FuncDecl) []Finding {
	name := functionName(fn)
	findings := []Finding{}
	if fn.Body != nil {
		lines := s.fset.Position(fn.End()).Line - s.fset.Position(fn.Pos()).Line + 1
		if lines > 120 {
			findings = append(findings, Finding{ID: src.path + ":func:" + name + ":lines", Rule: "function_lines", Value: lines, Limit: 120, Detail: "function exceeds 120 lines"})
		}
		complexity := cyclomatic(fn.Body)
		if complexity > 20 {
			findings = append(findings, Finding{ID: src.path + ":func:" + name + ":complexity", Rule: "complexity", Value: complexity, Limit: 20, Detail: "cyclomatic complexity exceeds 20"})
		}
	}
	if ast.IsExported(fn.Name.Name) && s.containsUntypedMap(fn.Type, src, map[string]bool{}) {
		findings = append(findings, signatureFinding(src.path, name))
	}
	return findings
}

func (s *scanner) exportedTypeFindings(src *source, decl *ast.GenDecl) []Finding {
	findings := []Finding{}
	for _, spec := range decl.Specs {
		typed, ok := spec.(*ast.TypeSpec)
		if !ok || !ast.IsExported(typed.Name.Name) {
			continue
		}
		if fields, ok := typed.Type.(*ast.StructType); ok {
			for _, field := range fields.Fields.List {
				if !s.containsUntypedMap(field.Type, src, map[string]bool{}) {
					continue
				}
				for _, name := range field.Names {
					if ast.IsExported(name.Name) {
						findings = append(findings, signatureFinding(src.path, typed.Name.Name+"."+name.Name))
					}
				}
				if len(field.Names) == 0 {
					findings = append(findings, signatureFinding(src.path, typed.Name.Name+".embedded"))
				}
			}
			continue
		}
		if s.containsUntypedMap(typed.Type, src, map[string]bool{}) {
			findings = append(findings, signatureFinding(src.path, typed.Name.Name))
		}
	}
	return findings
}

func signatureFinding(path, name string) Finding {
	return Finding{ID: path + ":signature:" + name, Rule: "untyped_protocol_map", Value: 1, Limit: 0, Detail: "exported protocol exposes an untyped map; use a DTO or json.RawMessage at the serialization boundary"}
}

func functionName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	return receiverName(fn.Recv.List[0].Type) + "." + fn.Name.Name
}

func receiverName(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.StarExpr:
		return receiverName(typed.X)
	case *ast.IndexExpr:
		return receiverName(typed.X)
	case *ast.IndexListExpr:
		return receiverName(typed.X)
	case *ast.Ident:
		return typed.Name
	default:
		return "receiver"
	}
}

func cyclomatic(body *ast.BlockStmt) int {
	complexity := 1
	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			complexity++
		case *ast.CaseClause:
			if typed.List != nil {
				complexity++
			}
		case *ast.CommClause:
			if typed.Comm != nil {
				complexity++
			}
		case *ast.BinaryExpr:
			if typed.Op == token.LAND || typed.Op == token.LOR {
				complexity++
			}
		}
		return true
	})
	return complexity
}

func (s *scanner) containsUntypedMap(expr ast.Expr, src *source, seen map[string]bool) bool {
	if expr == nil {
		return false
	}
	if m, ok := expr.(*ast.MapType); ok && s.containsAny(m.Value, src, map[string]bool{}) {
		return true
	}
	if resolved, owner, key, ok := s.resolve(expr, src); ok {
		if seen[key] {
			return false
		}
		seen[key] = true
		return s.containsUntypedMap(resolved, owner, seen)
	}
	for _, child := range expressionChildren(expr) {
		if s.containsUntypedMap(child, src, seen) {
			return true
		}
	}
	return false
}

func (s *scanner) containsAny(expr ast.Expr, src *source, seen map[string]bool) bool {
	if ident, ok := expr.(*ast.Ident); ok && ident.Name == "any" {
		return true
	}
	if iface, ok := expr.(*ast.InterfaceType); ok && len(iface.Methods.List) == 0 {
		return true
	}
	if resolved, owner, key, ok := s.resolve(expr, src); ok {
		if seen[key] {
			return false
		}
		seen[key] = true
		return s.containsAny(resolved, owner, seen)
	}
	for _, child := range expressionChildren(expr) {
		if s.containsAny(child, src, seen) {
			return true
		}
	}
	return false
}

func (s *scanner) resolve(expr ast.Expr, src *source) (ast.Expr, *source, string, bool) {
	key := ""
	switch typed := expr.(type) {
	case *ast.Ident:
		key = src.pkg + "." + typed.Name
	case *ast.SelectorExpr:
		if name, ok := typed.X.(*ast.Ident); ok {
			key = src.imports[name.Name] + "." + typed.Sel.Name
		}
	}
	decl, ok := s.types[key]
	return decl.expr, decl.src, key, ok
}

func expressionChildren(expr ast.Expr) []ast.Expr {
	out := []ast.Expr{}
	fields := func(list *ast.FieldList, exportedOnly bool) {
		if list == nil {
			return
		}
		for _, field := range list.List {
			visible := !exportedOnly || len(field.Names) == 0
			for _, name := range field.Names {
				visible = visible || ast.IsExported(name.Name)
			}
			if visible {
				out = append(out, field.Type)
			}
		}
	}
	switch typed := expr.(type) {
	case *ast.MapType:
		out = append(out, typed.Key, typed.Value)
	case *ast.ArrayType:
		out = append(out, typed.Elt)
	case *ast.StarExpr:
		out = append(out, typed.X)
	case *ast.ParenExpr:
		out = append(out, typed.X)
	case *ast.Ellipsis:
		out = append(out, typed.Elt)
	case *ast.ChanType:
		out = append(out, typed.Value)
	case *ast.FuncType:
		fields(typed.Params, false)
		fields(typed.Results, false)
	case *ast.InterfaceType:
		fields(typed.Methods, true)
	case *ast.StructType:
		fields(typed.Fields, true)
	case *ast.IndexExpr:
		out = append(out, typed.X, typed.Index)
	case *ast.IndexListExpr:
		out = append(out, typed.X)
		out = append(out, typed.Indices...)
	}
	return out
}

func FormatFindings(findings []Finding) string {
	var text strings.Builder
	for _, finding := range findings {
		text.WriteString(finding.ID + ": " + finding.Detail + "\n")
	}
	return text.String()
}

// DomainEntry is one row of the domain registry: a bounded context, the
// package that implements it, its kind and the evidence that justifies it.
type DomainEntry struct {
	Domain   string `json:"domain"`
	Package  string `json:"package"`
	Kind     string `json:"kind"`
	Evidence string `json:"evidence"`
}

// Domain kinds classify how a domain package is allowed to reach the rest.
const (
	DomainKindCore           = "core"
	DomainKindAspect         = "aspect"
	DomainKindPluggable      = "pluggable"
	DomainKindLeaf           = "leaf"
	DomainKindInterfaceFirst = "interface-first"
)

// DecodeDomainEntries parses the domain registry document and rejects rows
// that cannot be acted on: missing fields, unknown kinds or duplicate domains.
func DecodeDomainEntries(body []byte) ([]DomainEntry, error) {
	var doc struct {
		Domains []DomainEntry `json:"domains"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	if len(doc.Domains) == 0 {
		return nil, fmt.Errorf("domain registry must declare at least one domain")
	}
	seen := map[string]bool{}
	for _, entry := range doc.Domains {
		if strings.TrimSpace(entry.Domain) == "" || strings.TrimSpace(entry.Package) == "" || strings.TrimSpace(entry.Kind) == "" || strings.TrimSpace(entry.Evidence) == "" {
			return nil, fmt.Errorf("domain registry entry requires domain, package, kind and evidence")
		}
		if !knownDomainKind(entry.Kind) {
			return nil, fmt.Errorf("unknown domain kind %q", entry.Kind)
		}
		if seen[entry.Domain] {
			return nil, fmt.Errorf("duplicate domain %q", entry.Domain)
		}
		seen[entry.Domain] = true
	}
	return doc.Domains, nil
}

func knownDomainKind(kind string) bool {
	switch kind {
	case DomainKindCore, DomainKindAspect, DomainKindPluggable, DomainKindLeaf, DomainKindInterfaceFirst:
		return true
	}
	return false
}

// CheckDomainImports reports domain packages that import internal/app or
// internal/service. Registered allowances may hide a finding, but the
// allowance must shrink once the import is gone.
func CheckDomainImports(backendRoot string, baseline Baseline) ([]Finding, error) {
	internalRoot := filepath.Join(backendRoot, "internal")
	fset := token.NewFileSet()
	findings := []Finding{}
	err := filepath.WalkDir(internalRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(internalRoot, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel == "." {
				return nil
			}
			if skipDomainDirectory(entry.Name()) {
				return filepath.SkipDir
			}
			if !strings.Contains(rel, "/") && domainConsumerDirectory(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if domainConsumerDirectory(domainFirstSegment(domainDirOf(rel))) {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		file, parseErr := parser.ParseFile(fset, path, content, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		fileRel, relErr := filepath.Rel(backendRoot, path)
		if relErr != nil {
			return relErr
		}
		fileRel = filepath.ToSlash(fileRel)
		for _, spec := range file.Imports {
			imported, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil || imported == "" {
				continue
			}
			if !forbiddenDomainImport(imported) {
				continue
			}
			findings = append(findings, Finding{ID: fileRel + ":domain_import:" + imported, Rule: "domain_import", Value: 1, Limit: 0, Detail: "domain packages must not import internal/app or internal/service"})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return applyDomainBaseline(findings, domainImportAllowances(baseline)), nil
}

// domainImportAllowances narrows the shared baseline to the domain import
// rule family. baseline.json is shared by several rule families and each
// family only consumes the allowance ids carrying its own rule prefix, so
// allowances of other families never reach this gate.
func domainImportAllowances(baseline Baseline) Baseline {
	narrowed := Baseline{Version: baseline.Version}
	for _, row := range baseline.Allowances {
		if strings.Contains(row.ID, ":domain_import:") {
			narrowed.Allowances = append(narrowed.Allowances, row)
		}
	}
	return narrowed
}

func applyDomainBaseline(findings []Finding, baseline Baseline) []Finding {
	allowed := make(map[string]Allowance)
	for _, row := range baseline.Allowances {
		allowed[row.ID] = row
	}
	out := []Finding{}
	for _, finding := range findings {
		row, ok := allowed[finding.ID]
		delete(allowed, finding.ID)
		if !ok {
			out = append(out, finding)
			continue
		}
		if finding.Value > row.Max {
			finding.Limit = row.Max
			out = append(out, finding)
		}
		if finding.Value < row.Max {
			out = append(out, Finding{ID: finding.ID, Rule: "stale_baseline", Value: finding.Value, Limit: row.Max, Detail: "lower the existing baseline to the improved value; do not restore old debt"})
		}
	}
	for id, row := range allowed {
		out = append(out, Finding{ID: id, Rule: "stale_baseline", Limit: row.Max, Detail: "remove resolved baseline allowance"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func forbiddenDomainImport(importPath string) bool {
	if strings.Contains(importPath, "/internal/app") && pathBoundary(importPath, "/internal/app") {
		return true
	}
	return strings.Contains(importPath, "/internal/service") && pathBoundary(importPath, "/internal/service")
}

// domainConsumerDirectory lists the composition roots that are allowed to
// depend on internal/app and internal/service.
func domainConsumerDirectory(name string) bool {
	switch name {
	case "app", "service", "kernel", "platform", "handler", "cmd", "database":
		return true
	}
	return false
}

func skipDomainDirectory(name string) bool {
	switch name {
	case "vendor", "testdata", "node_modules":
		return true
	}
	return false
}

func domainFirstSegment(dir string) string {
	if dir == "" || dir == "." {
		return ""
	}
	first, _, _ := strings.Cut(dir, "/")
	return first
}

func domainDirOf(rel string) string {
	if idx := strings.LastIndex(rel, "/"); idx >= 0 {
		return rel[:idx]
	}
	return ""
}

// CheckDomainRegistry validates the domain registry: every entry must point
// at a real package under internal/, and every top-level internal directory
// must be claimed by at least one entry.
func CheckDomainRegistry(backendRoot string, entries []DomainEntry) ([]Finding, error) {
	internalRoot := filepath.Join(backendRoot, "internal")
	findings := []Finding{}
	claimed := map[string]bool{}
	for _, entry := range entries {
		pkg := filepath.ToSlash(strings.TrimSpace(entry.Package))
		if !domainPackageInsideInternal(pkg) {
			findings = append(findings, Finding{ID: "domains:outside:" + pkg, Rule: "domain_registry", Value: 1, Limit: 0, Detail: "domain registry package must stay under internal/"})
			continue
		}
		if !domainPackageHasGoFiles(filepath.Join(backendRoot, filepath.FromSlash(pkg))) {
			findings = append(findings, Finding{ID: "domains:" + pkg, Rule: "domain_registry", Value: 1, Limit: 0, Detail: "domain registry package must exist under internal/ and contain at least one Go file"})
			continue
		}
		claimed[pkg] = true
	}
	dirs, err := os.ReadDir(internalRoot)
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		// go toolchain 忽略以 `_` 或 `.` 开头的目录，它们永远不可能是包目录，
		// 因此不可能（也不应该）被域登记条目认领（例如物理搬出域的 internal/_detached）。
		if strings.HasPrefix(dir.Name(), "_") || strings.HasPrefix(dir.Name(), ".") {
			continue
		}
		if !domainDirectoryClaimed(dir.Name(), claimed) {
			findings = append(findings, Finding{ID: "domains:uncovered:" + dir.Name(), Rule: "domain_registry", Value: 1, Limit: 0, Detail: "internal directory is not covered by any domain registry entry"})
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings, nil
}

func domainPackageInsideInternal(pkg string) bool {
	if pkg == "" || strings.HasPrefix(pkg, "/") || filepath.IsAbs(pkg) {
		return false
	}
	if !strings.HasPrefix(pkg, "internal/") {
		return false
	}
	for _, segment := range strings.Split(pkg, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}

func domainPackageHasGoFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".go") {
			return true
		}
	}
	return false
}

func domainDirectoryClaimed(name string, claimed map[string]bool) bool {
	for pkg := range claimed {
		if pkg == "internal/"+name || strings.HasPrefix(pkg, "internal/"+name+"/") {
			return true
		}
	}
	return false
}
