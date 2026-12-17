package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestProblemCodesAreListed reads the code of this package and of the store for every code a
// problem can carry, and holds it against the enum of Problem.Code. The pages have words for
// each code in that enum (a test of theirs reads api/openapi.json), so a code that is sent but
// not listed is shown to people as the server's English detail; one listed but never sent is
// words nobody reads. The list was written by hand once and had fallen behind: offer_changed
// was sent and not in it.
func TestProblemCodesAreListed(t *testing.T) {
	sent := map[string]string{}
	// unread are the places where a code is not a string in the code, by the function they are
	// in. Only these two may pass a code on: fieldProblem takes it from its caller (read at the
	// call), and fail takes a FieldError's (read where the store makes one).
	unread := map[string]bool{}
	for _, dir := range []string{".", "../store"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				codesIn(fn, name, sent, unread)
			}
		}
	}
	for fn := range unread {
		if fn != "fieldProblem" && fn != "fail" {
			t.Errorf("%s makes a problem with a code that is not written out; write it out, so that this test can check it is listed", fn)
		}
	}
	if len(sent) < 20 {
		// Far fewer than there are: the reading above went wrong, and the test would pass on
		// nothing.
		t.Fatalf("found only %d codes: %v", len(sent), sent)
	}

	f, _ := reflect.TypeFor[Problem]().FieldByName("Code")
	listed := strings.Split(f.Tag.Get("enum"), ",")
	for code, where := range sent {
		if !slices.Contains(listed, code) {
			t.Errorf("%s sends the code %q, which Problem.Code does not list", where, code)
		}
	}
	for _, code := range listed {
		if _, ok := sent[code]; !ok {
			t.Errorf("Problem.Code lists %q, which nothing sends", code)
		}
	}
}

// codesIn adds the codes fn gives problems to sent, each with where it was found. A code is
// the second argument of problem and fieldProblem, the Code of a FieldError, a value codeOf
// returns, or a string set as a problem's Code.
func codesIn(fn *ast.FuncDecl, file string, sent map[string]string, unread map[string]bool) {
	add := func(e ast.Expr) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			unread[fn.Name.Name] = true
			return
		}
		code, err := strconv.Unquote(lit.Value)
		// An empty code is left to codeOf, whose codes are read from its own returns.
		if err == nil && code != "" {
			sent[code] = file + " " + fn.Name.Name
		}
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "problem" || id.Name == "fieldProblem") && len(n.Args) > 1 {
				add(n.Args[1])
			}
		case *ast.CompositeLit:
			if isFieldError(n.Type) {
				for _, el := range n.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Code" {
							add(kv.Value)
						}
					}
				}
			}
		case *ast.ReturnStmt:
			if fn.Name.Name == "codeOf" {
				for _, r := range n.Results {
					add(r)
				}
			}
		case *ast.AssignStmt:
			// p.Code = "invalid": a problem whose code is decided after it is made.
			for i, l := range n.Lhs {
				if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "Code" && i < len(n.Rhs) {
					add(n.Rhs[i])
				}
			}
		}
		return true
	})
}

// isFieldError tells whether a composite literal's type is the store's FieldError, named from
// inside the store or from here.
func isFieldError(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "FieldError"
	case *ast.SelectorExpr:
		return x.Sel.Name == "FieldError"
	}
	return false
}
