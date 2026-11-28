package analyzer

import "testing"

func TestTemplatePaths(t *testing.T) {
	for _, path := range []string{
		"src/language/language_type.tera.rs",
		"templates/page.html.j2",
		"views/index.hbs",
	} {
		if !isTemplatePath(path) {
			t.Fatalf("expected template path: %s", path)
		}
	}
	for _, path := range []string{"src/main.rs", "internal/analyzer/analyzer.go", "src/app.tsx"} {
		if isTemplatePath(path) {
			t.Fatalf("unexpected template path: %s", path)
		}
	}
}

func TestTemplateContent(t *testing.T) {
	if !isTemplateContent([]byte("enum Language { {% for key in keys %} {{ key }} {% endfor %} }")) {
		t.Fatal("expected Tera template content")
	}
	if isTemplateContent([]byte(`println!("{{}}");`)) {
		t.Fatal("bare Rust format braces are not a template")
	}
}

func TestFixturePaths(t *testing.T) {
	for _, path := range []string{
		"tests/data/c.c",
		"testdata/invalid.go",
		"fixtures/broken.ts",
		"pkg/test/fixtures/nope.rs",
	} {
		if !isFixturePath(path) {
			t.Fatalf("expected fixture path: %s", path)
		}
	}
	for _, path := range []string{"src/main.rs", "internal/analyzer/analyzer.go", "tests/helpers.go"} {
		if isFixturePath(path) {
			t.Fatalf("unexpected fixture path: %s", path)
		}
	}
}

func TestTestPaths(t *testing.T) {
	for _, path := range []string{
		"huma_test.go",
		"src/test/java/FooTest.java",
		"tests/test_parser.py",
		"src/__tests__/app.test.ts",
		"pkg/spec/runner.rb",
	} {
		if !isTestPath(path) {
			t.Fatalf("expected test path: %s", path)
		}
	}
	for _, path := range []string{"src/main.go", "internal/analyzer/analyzer.go", "src/app.tsx"} {
		if isTestPath(path) {
			t.Fatalf("unexpected test path: %s", path)
		}
	}
}

func TestGeneratedPaths(t *testing.T) {
	for _, path := range []string{
		"src/parser.c",
		"src/tree_sitter/parser.h",
		"bindings/node/binding.cc",
		"internal/api/service.pb.go",
		"web/widgets.min.js",
		"generated/schema.ts",
	} {
		if !isGeneratedPath(path) {
			t.Fatalf("expected generated path: %s", path)
		}
	}
	for _, path := range []string{"src/main.go", "src/parser.ts", "bindings/python/__init__.py"} {
		if isGeneratedPath(path) {
			t.Fatalf("unexpected generated path: %s", path)
		}
	}
}
