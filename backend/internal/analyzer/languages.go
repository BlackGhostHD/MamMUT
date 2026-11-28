package analyzer

import (
	"path/filepath"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_bash "github.com/tree-sitter/tree-sitter-bash/bindings/go"
	tree_sitter_c_sharp "github.com/tree-sitter/tree-sitter-c-sharp/bindings/go"
	tree_sitter_c "github.com/tree-sitter/tree-sitter-c/bindings/go"
	tree_sitter_cpp "github.com/tree-sitter/tree-sitter-cpp/bindings/go"
	tree_sitter_go "github.com/tree-sitter/tree-sitter-go/bindings/go"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"
	tree_sitter_javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tree_sitter_php "github.com/tree-sitter/tree-sitter-php/bindings/go"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tree_sitter_ruby "github.com/tree-sitter/tree-sitter-ruby/bindings/go"
	tree_sitter_rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	tree_sitter_typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

type grammar struct {
	id     string
	name   string
	exts   []string
	sitter *sitter.Language
}

var grammars = []grammar{
	{"go", "Go", []string{".go"}, sitter.NewLanguage(tree_sitter_go.Language())},
	{"javascript", "JavaScript", []string{".js", ".jsx", ".mjs", ".cjs"}, sitter.NewLanguage(tree_sitter_javascript.Language())},
	{"typescript", "TypeScript", []string{".ts", ".mts", ".cts"}, sitter.NewLanguage(tree_sitter_typescript.LanguageTypescript())},
	{"tsx", "TSX", []string{".tsx"}, sitter.NewLanguage(tree_sitter_typescript.LanguageTSX())},
	{"python", "Python", []string{".py", ".pyi"}, sitter.NewLanguage(tree_sitter_python.Language())},
	{"rust", "Rust", []string{".rs"}, sitter.NewLanguage(tree_sitter_rust.Language())},
	{"java", "Java", []string{".java"}, sitter.NewLanguage(tree_sitter_java.Language())},
	{"c", "C", []string{".c", ".h"}, sitter.NewLanguage(tree_sitter_c.Language())},
	{"cpp", "C++", []string{".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx"}, sitter.NewLanguage(tree_sitter_cpp.Language())},
	{"csharp", "C#", []string{".cs"}, sitter.NewLanguage(tree_sitter_c_sharp.Language())},
	{"ruby", "Ruby", []string{".rb"}, sitter.NewLanguage(tree_sitter_ruby.Language())},
	{"php", "PHP", []string{".php"}, sitter.NewLanguage(tree_sitter_php.LanguagePHP())},
	{"bash", "Bash", []string{".sh", ".bash"}, sitter.NewLanguage(tree_sitter_bash.Language())},
}

var grammarsByExt = func() map[string]*grammar {
	m := make(map[string]*grammar)
	for i := range grammars {
		for _, ext := range grammars[i].exts {
			m[ext] = &grammars[i]
		}
	}
	return m
}()

// grammarForPath returns the grammar for a file, based on its extension.
func grammarForPath(path string) (*grammar, bool) {
	g, ok := grammarsByExt[strings.ToLower(filepath.Ext(path))]
	return g, ok
}
