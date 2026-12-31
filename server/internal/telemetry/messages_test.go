package telemetry

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestMessagesAreFixed holds what toSend relies on: the message of every
// log call in the server is a text written there. What varies is an
// attribute, which is sent only when its key is in kept.
func TestMessagesAreFixed(t *testing.T) {
	calls := 0
	for _, dir := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			files := token.NewFileSet()
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if on, ok := fn.X.(*ast.Ident); ok && on.Name == "http" { // http.Error
					return true
				}
				at := 0
				switch fn.Sel.Name {
				case "Debug", "Info", "Warn", "Error":
				case "DebugContext", "InfoContext", "WarnContext", "ErrorContext":
					at = 1
				case "Log", "LogAttrs":
					at = 2
				default:
					return true
				}
				if len(call.Args) <= at { // an error's Error()
					return true
				}
				calls++
				if !written(call.Args[at]) {
					t.Errorf("%s: the message is not a fixed text: put what varies in an attribute", files.Position(call.Pos()))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls < 150 {
		t.Fatalf("only %d log calls were read", calls)
	}
}

// written says whether e is a text in the code, or some joined by "+".
func written(e ast.Expr) bool {
	if both, ok := e.(*ast.BinaryExpr); ok {
		return written(both.X) && written(both.Y)
	}
	_, ok := e.(*ast.BasicLit)
	return ok
}
