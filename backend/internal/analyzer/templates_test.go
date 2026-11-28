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
