package textsafe

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const ansiPath = "github.com/charmbracelet/x/ansi"

// allowedStrip lists the non-test files that may use ansi.Strip. It is not a
// sanitiser (it leaves C0, C1 and bidi controls): shown text goes through
// textsafe, and textsafe.DropSGR drops colour.
var allowedStrip = map[string]bool{
	"internal/ui/views/joblog/view.go":      true, // search compares raw text
	"internal/ui/views/joblog/selection.go": true, // clipped by textsafe.Clip right after
	"internal/ui/uitest/uitest.go":          true, // test helper
}

// goFiles lists the non-test Go files under root.
func goFiles(t *testing.T, root fs.FS) []string {
	t.Helper()
	var files []string
	err := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && p != "." && skippedDir(d.Name()):
			return fs.SkipDir
		case !d.IsDir() && checkable(p):
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// stripUses returns the files under root that refer to ansi.Strip, called or
// used as a value, through any import name or a dot import, and are not allowed.
func stripUses(t *testing.T, root fs.FS, allowed map[string]bool) []string {
	t.Helper()
	var bad []string
	for _, p := range goFiles(t, root) {
		if allowed[p] {
			continue
		}
		src, err := fs.ReadFile(root, p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if usesStrip(f) {
			bad = append(bad, p)
		}
	}
	return bad
}

// skippedDir reports directories the go tool ignores (names starting with "."
// or "_", testdata) and vendored or downloaded code. CI keeps the module cache
// in .go/ inside the checkout.
func skippedDir(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
		name == "testdata" || name == "vendor" || name == "node_modules"
}

func checkable(p string) bool {
	return strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go")
}

func usesStrip(f *ast.File) bool {
	names, dot := map[string]bool{}, false
	for _, imp := range f.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path != ansiPath {
			continue
		}
		switch {
		case imp.Name == nil:
			names["ansi"] = true
		case imp.Name.Name == ".":
			dot = true
		case imp.Name.Name != "_":
			names[imp.Name.Name] = true
		}
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && names[id.Name] && x.Sel.Name == "Strip" {
				found = true
			}
		case *ast.Ident:
			if dot && x.Name == "Strip" {
				found = true
			}
		}
		return !found
	})
	return found
}

func TestAnsiStripOnlyWhereAllowed(t *testing.T) {
	for _, p := range stripUses(t, os.DirFS(filepath.Join("..", "..")), allowedStrip) {
		t.Errorf("%s uses ansi.Strip: use textsafe (DropSGR after Row) or add it to the allow-list with a reason", p)
	}
}

func TestAnsiStripCheckCatchesViolations(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"call.go":    "package a\nimport \"github.com/charmbracelet/x/ansi\"\nvar _ = ansi.Strip(\"x\")\n",
		"alias.go":   "package a\nimport x \"github.com/charmbracelet/x/ansi\"\nvar _ = x.Strip(\"x\")\n",
		"value.go":   "package a\nimport \"github.com/charmbracelet/x/ansi\"\nvar f = ansi.Strip\n",
		"dot.go":     "package a\nimport . \"github.com/charmbracelet/x/ansi\"\nvar _ = Strip(\"x\")\n",
		"fine.go":    "package a\nimport \"github.com/charmbracelet/x/ansi\"\nvar _ = ansi.StringWidth(\"x\")\n",
		"other.go":   "package a\nimport ansi \"example.com/other\"\nvar _ = ansi.Strip(\"x\")\n",
		"x_test.go":  "package a\nimport \"github.com/charmbracelet/x/ansi\"\nvar _ = ansi.Strip(\"x\")\n",
		"allowed.go": "package a\nimport \"github.com/charmbracelet/x/ansi\"\nvar _ = ansi.Strip(\"x\")\n",
		// The module cache, testdata and vendor are skipped, even when a file
		// there does not parse.
		".go/pkg/mod/m/broken.go": "package m\nfunc f() {\n",
		"testdata/broken.go":      "package m\nfunc f() {\n",
		"vendor/m/strip.go":       "package m\nimport \"github.com/charmbracelet/x/ansi\"\nvar _ = ansi.Strip(\"x\")\n",
	}
	for name, src := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Join(stripUses(t, os.DirFS(dir), map[string]bool{"allowed.go": true}), " ")
	for _, want := range []string{"call.go", "alias.go", "value.go", "dot.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s not flagged (got %q)", want, got)
		}
	}
	for _, not := range []string{"fine.go", "other.go", "x_test.go", "allowed.go", "vendor/m/strip.go"} {
		if strings.Contains(got, not) {
			t.Errorf("%s wrongly flagged", not)
		}
	}
}
