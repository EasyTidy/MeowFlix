package i18n

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// declaredKeys parses keys.go and returns every Key constant value. Reading the
// source instead of listing names keeps this in sync automatically.
func declaredKeys(t *testing.T) map[Key]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "keys.go", nil, 0)
	if err != nil {
		t.Fatalf("parse keys.go: %v", err)
	}
	out := map[Key]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		id, ok := vs.Type.(*ast.Ident)
		if !ok || id.Name != "Key" {
			return true
		}
		for _, v := range vs.Values {
			lit, ok := v.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			s, err := strconv.Unquote(lit.Value)
			if err == nil {
				out[Key(s)] = true
			}
		}
		return true
	})
	return out
}

// TestEveryMessageTranslated requires the declared keys, the Chinese source and
// the English fallback to line up exactly. Any other registered language may be
// partial, but its keys must be declared — that is what catches a typo.
func TestEveryMessageTranslated(t *testing.T) {
	declared := declaredKeys(t)
	if len(declared) < 50 {
		t.Fatalf("parsed only %d keys; keys.go no longer matches the parser", len(declared))
	}
	for key := range declared {
		if _, ok := zhMessages[key]; !ok {
			t.Errorf("zh is missing %q", key)
		}
		if _, ok := enMessages[key]; !ok {
			t.Errorf("en is missing %q", key)
		}
	}
	for key := range zhMessages {
		if !declared[key] {
			t.Errorf("zh has %q, which keys.go does not declare", key)
		}
	}
	for key := range enMessages {
		if !declared[key] {
			t.Errorf("en has %q, which keys.go does not declare", key)
		}
	}
	for lang, table := range catalog {
		if lang == ZH || lang == EN {
			continue
		}
		done := 0
		for key := range table {
			if !declared[key] {
				t.Errorf("%s has an unknown key %q", lang, key)
				continue
			}
			done++
		}
		if done < len(declared) {
			t.Logf("%s: %d of %d messages translated", lang, done, len(declared))
		}
	}
	t.Logf("%d keys, %d zh messages, %d en messages", len(declared), len(zhMessages), len(enMessages))
}

// TestNoChineseLiteralArguments walks the call sites and fails when a Chinese
// string literal is passed straight to T / M / Errorf. Go lets an untyped
// string constant convert to Key silently, so that compiles but bypasses the
// tables — a runtime-only bug, caught here instead. Parsing the AST keeps this
// from flagging Chinese inside unrelated string literals (scripts, tests).
func TestNoChineseLiteralArguments(t *testing.T) {
	cjk := regexp.MustCompile(`\p{Han}`)
	i18nDir := filepath.Join("internal", "i18n")
	fset := token.NewFileSet()
	_ = filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if strings.Contains(path, i18nDir) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := calleeName(call.Fun)
			if name != "T" && name != "M" && name != "Errorf" {
				return true
			}
			for _, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				s, err := strconv.Unquote(lit.Value)
				if err == nil && cjk.MatchString(s) {
					t.Errorf("%s: %s(%q) — pass an i18n.Key constant", fset.Position(lit.Pos()), name, s)
				}
			}
			return true
		})
		return nil
	})
}

func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// fmtVerb matches a printf verb, including its flags and width.
var fmtVerb = regexp.MustCompile(`%[-+#0-9.*]*[a-zA-Z]`)

// TestEnglishKeepsFormatVerbs guards the one thing a translator can silently
// break: reordering or dropping a verb turns a message into garbage or panics
// at render time.
func TestEnglishKeepsFormatVerbs(t *testing.T) {
	for key, value := range enMessages {
		zh := fmtVerb.FindAllString(zhMessages[key], -1)
		en := fmtVerb.FindAllString(value, -1)
		if !slices.Equal(zh, en) {
			t.Errorf("%q: verbs %v != %v", key, zh, en)
		}
	}
}

// keyPattern is the shape every key should have: area.name in lower camel case.
var keyPattern = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*(\.[a-zA-Z0-9]+)+$`)

func TestKeyValuesAreStableIdentifiers(t *testing.T) {
	for key := range declaredKeys(t) {
		if !keyPattern.MatchString(string(key)) {
			t.Errorf("key %q should look like area.name", key)
		}
	}
}

// TestPartialLanguageFallsBackToEnglish documents the lookup chain: requested
// language, then English, then the identifier itself.
func TestPartialLanguageFallsBackToEnglish(t *testing.T) {
	catalog["xx"] = map[Key]string{KeyLibraryContinueWatching: "Xx continue"}
	defer delete(catalog, "xx")

	if got := T("xx", KeyLibraryContinueWatching); got != "Xx continue" {
		t.Errorf("translated key: %q", got)
	}
	if got := T("xx", KeyLibraryMovies); got != "Movies" {
		t.Errorf("untranslated key should fall back to English: %q", got)
	}
	if got := T("xx", Key("missing.key")); got != "missing.key" {
		t.Errorf("unknown key should surface the identifier: %q", got)
	}
}

func TestMsgRendersPerLanguage(t *testing.T) {
	err := Errorf(KeyStartServiceNotInstalled)
	m := M(KeyDaemonUIStartFailed, err)
	if got := m.In(ZH); got != "设置页启动失败：Windows 服务尚未安装" {
		t.Errorf("zh: %q", got)
	}
	if got := m.In(EN); got != "Settings page failed to start: The Windows service is not installed" {
		t.Errorf("en: %q", got)
	}
	wrapped := fmt.Errorf("context: %w", err)
	if ErrorIn(wrapped, EN) != wrapped.Error() {
		t.Error("an error that adds context keeps its own text")
	}
	if ErrorIn(errors.New("plain"), EN) != "plain" {
		t.Error("plain errors pass through")
	}
	if Normalize("en-US") != EN || Normalize("zh-Hans") != ZH {
		t.Error("normalize locales")
	}
	if Normalize("xx") != EN {
		t.Error("unknown tags fall back to English")
	}
	if Normalize("") != System() {
		t.Error("an empty language follows the system")
	}
}

func TestLanguagesListRegisteredTables(t *testing.T) {
	for _, want := range []string{"auto", ZH, EN} {
		if !slices.Contains(Languages, want) {
			t.Errorf("Languages is missing %q: %v", want, Languages)
		}
	}
	if Languages[0] != "auto" {
		t.Errorf("Languages should start with auto: %v", Languages)
	}
}
