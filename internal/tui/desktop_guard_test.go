package tui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	clipboardImport = "github.com/atotto/clipboard"
	execImport      = "os/exec"
	desktopFile     = "desktop.go"

	wantOpenSeam      = "desktop.OpenURL"
	wantClipboardSeam = "desktop.WriteClipboard"
	wantComputedSeam  = "desktop seam"
)

// desktopBinaries are the programs that reach the user's browser or clipboard.
var desktopBinaries = map[string]bool{
	"open": true, "xdg-open": true, "pbcopy": true, "xclip": true,
}

// genericRunners are the functions allowed to hand exec.Command a binary that
// is not a string literal: each runs an arbitrary program the user configured
// (custom commands, detached commands) or a diff tool, never a browser or the
// clipboard.
var genericRunners = map[string]bool{
	"execCommandCmd": true,
	"startDetached":  true,
	"runDifft":       true,
}

// scanDesktopLeaks parses one non-test source file and reports every way it
// reaches the browser or clipboard other than through the desktop seam.
func scanDesktopLeaks(t *testing.T, name, src string) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	require.NoError(t, err)

	var problems []string
	report := func(pos token.Pos, format string, args ...any) {
		p := fset.Position(pos)
		problems = append(problems, fmt.Sprintf("%s:%d: ", p.Filename, p.Line)+fmt.Sprintf(format, args...))
	}

	execName := ""
	for _, imp := range file.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		switch path {
		case clipboardImport:
			report(imp.Pos(), "imports %s outside %s — call desktop.WriteClipboard instead",
				clipboardImport, desktopFile)
		case execImport:
			execName = "exec"
			if imp.Name != nil {
				execName = imp.Name.Name
			}
		}
	}
	if execName == "" {
		return problems
	}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isExecCommand(call, execName) {
				return true
			}
			// CommandContext takes the context first, the binary second.
			binIdx := 0
			if call.Fun.(*ast.SelectorExpr).Sel.Name == "CommandContext" {
				binIdx = 1
			}
			if len(call.Args) <= binIdx {
				return true
			}
			if lit, ok := call.Args[binIdx].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				bin, _ := strconv.Unquote(lit.Value)
				if desktopBinaries[filepath.Base(bin)] {
					report(call.Pos(), "exec.Command(%q) outside %s — call desktop.OpenURL or "+
						"desktop.WriteClipboard instead", bin, desktopFile)
				}
				return true
			}
			if !genericRunners[fn.Name.Name] {
				report(call.Pos(), "exec.Command with a computed binary in %s — a browser or clipboard "+
					"call must go through the desktop seam (desktop.OpenURL, desktop.WriteClipboard); "+
					"a new generic runner must be added to genericRunners", fn.Name.Name)
			}
			return true
		})
	}
	return problems
}

func isExecCommand(call *ast.CallExpr, execName string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == execName && (sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext")
}

// TestDesktopReachedOnlyThroughSeam fails when a non-test file of this package
// other than desktop.go opens the browser or writes the clipboard directly.
// The seam is what TestMain swaps for a recorder; a call that bypasses it
// would open a page or overwrite the clipboard on every `just check`.
func TestDesktopReachedOnlyThroughSeam(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == desktopFile {
			continue
		}
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, p := range scanDesktopLeaks(t, f, string(raw)) {
			assert.Fail(t, "desktop side effect bypasses the seam", p)
		}
	}
}

func TestScanDesktopLeaks_FlagsBypasses(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "clipboard import",
			src:  "package tui\nimport _ \"github.com/atotto/clipboard\"\n",
			want: wantClipboardSeam,
		},
		{
			name: "literal open",
			src:  "package tui\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"open\", \"u\").Start() }\n",
			want: wantOpenSeam,
		},
		{
			name: "literal xdg-open by path",
			src: "package tui\nimport \"os/exec\"\n" +
				"func f() { _ = exec.Command(\"/usr/bin/xdg-open\", \"u\").Start() }\n",
			want: wantOpenSeam,
		},
		{
			name: "literal pbcopy via CommandContext",
			src: "package tui\nimport (\"context\"; \"os/exec\")\n" +
				"func f() { _ = exec.CommandContext(context.TODO(), \"pbcopy\") }\n",
			want: wantClipboardSeam,
		},
		{
			name: "computed binary outside a generic runner",
			src:  "package tui\nimport \"os/exec\"\nfunc f(b string) { _ = exec.Command(b).Start() }\n",
			want: wantComputedSeam,
		},
		{
			name: "aliased exec import",
			src:  "package tui\nimport sh \"os/exec\"\nfunc f() { _ = sh.Command(\"xclip\").Start() }\n",
			want: wantClipboardSeam,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := scanDesktopLeaks(t, "bad.go", tc.src)
			require.Len(t, got, 1)
			assert.Contains(t, got[0], tc.want)
		})
	}
}

func TestScanDesktopLeaks_AllowsGenericRunners(t *testing.T) {
	src := "package tui\nimport \"os/exec\"\n" +
		"func startDetached(b string) { _ = exec.Command(b).Start() }\n" +
		"func other() { _ = exec.Command(\"git\", \"status\").Run() }\n"
	assert.Empty(t, scanDesktopLeaks(t, "ok.go", src))
}
