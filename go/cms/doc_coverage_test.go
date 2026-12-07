package cms_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// TestExportedNamesAreDocumented keeps go doc complete: every exported
// function, method, type, constant and variable of the module's packages
// carries a doc comment (struct fields are left to judgment).
func TestExportedNamesAreDocumented(t *testing.T) {
	for _, dir := range []string{".", "blocks", "lang", "mdtext", "richtext", "../activitylog", "../skills"} {
		for _, name := range undocumented(t, dir) {
			t.Errorf("%s: %s has no doc comment", dir, name)
		}
	}
}

func undocumented(t *testing.T, dir string) []string {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, pkg := range pkgs {
		types := exportedTypes(pkg)
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				missing = append(missing, undocumentedIn(decl, types)...)
			}
		}
	}

	return missing
}

func exportedTypes(pkg *ast.Package) map[string]bool {
	out := map[string]bool{}
	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.TYPE {
				for _, spec := range g.Specs {
					if ts := spec.(*ast.TypeSpec); ts.Name.IsExported() {
						out[ts.Name.Name] = true
					}
				}
			}
		}
	}

	return out
}

func undocumentedIn(decl ast.Decl, types map[string]bool) []string {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if !d.Name.IsExported() || d.Doc != nil {
			return nil
		}
		if d.Recv == nil {
			return []string{d.Name.Name}
		}
		if recv := receiverName(d.Recv.List[0].Type); types[recv] {
			return []string{recv + "." + d.Name.Name}
		}
	case *ast.GenDecl:
		if d.Tok == token.IMPORT || d.Doc != nil {
			return nil
		}
		var out []string
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() && s.Doc == nil {
					out = append(out, s.Name.Name)
				}
			case *ast.ValueSpec:
				for _, n := range s.Names {
					if n.IsExported() && s.Doc == nil && s.Comment == nil {
						out = append(out, n.Name)
					}
				}
			}
		}

		return out
	}

	return nil
}

func receiverName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiverName(e.X)
	case *ast.IndexExpr:
		return receiverName(e.X)
	case *ast.IndexListExpr:
		return receiverName(e.X)
	case *ast.Ident:
		return e.Name
	}

	return ""
}
