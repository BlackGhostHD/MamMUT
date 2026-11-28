package analyzer

import (
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

type importRef struct {
	Kind string
	Spec string
}

func extractImports(languageID string, root *sitter.Node, src []byte) []importRef {
	refs := make([]importRef, 0)
	seen := make(map[string]bool)
	add := func(kind, spec string) {
		spec = strings.TrimSpace(spec)
		if spec == "" {
			return
		}
		key := kind + "\x00" + spec
		if seen[key] {
			return
		}
		seen[key] = true
		refs = append(refs, importRef{Kind: kind, Spec: spec})
	}

	walkTree(root, func(n *sitter.Node) {
		switch languageID {
		case "go":
			if n.Kind() == "import_spec" {
				if p := n.ChildByFieldName("path"); p != nil {
					add("import", literalText(p, src))
				}
			}
		case "javascript", "typescript", "tsx":
			switch n.Kind() {
			case "import_statement", "export_statement":
				if source := n.ChildByFieldName("source"); source != nil {
					add("import", literalText(source, src))
				}
			case "call_expression":
				fn := n.ChildByFieldName("function")
				if fn == nil {
					return
				}
				name := fn.Utf8Text(src)
				if name != "require" && fn.Kind() != "import" {
					return
				}
				if args := n.ChildByFieldName("arguments"); args != nil {
					kind := "require"
					if fn.Kind() == "import" {
						kind = "dynamic import"
					}
					if spec := firstStringLiteral(args, src); spec != "" {
						add(kind, spec)
					}
				}
			}
		case "python":
			switch n.Kind() {
			case "import_statement":
				for i := range n.NamedChildCount() {
					child := n.NamedChild(i)
					switch child.Kind() {
					case "dotted_name":
						add("import", child.Utf8Text(src))
					case "aliased_import":
						if name := child.ChildByFieldName("name"); name != nil {
							add("import", name.Utf8Text(src))
						}
					}
				}
			case "import_from_statement":
				if module := n.ChildByFieldName("module_name"); module != nil {
					add("from", module.Utf8Text(src))
				}
			}
		case "rust":
			switch n.Kind() {
			case "mod_item":
				if n.ChildByFieldName("body") != nil {
					return
				}
				if name := n.ChildByFieldName("name"); name != nil {
					add("mod", name.Utf8Text(src))
				}
			case "use_declaration":
				arg := n.ChildByFieldName("argument")
				if arg == nil {
					return
				}
				spec := strings.TrimSuffix(strings.TrimSpace(arg.Utf8Text(src)), ";")
				if i := strings.Index(spec, "{"); i >= 0 {
					spec = strings.TrimSuffix(strings.TrimSpace(spec[:i]), "::")
				}
				if i := strings.Index(spec, " as "); i >= 0 {
					spec = strings.TrimSpace(spec[:i])
				}
				add("use", strings.Join(strings.Fields(spec), ""))
			}
		case "java":
			if n.Kind() == "import_declaration" {
				spec := strings.TrimSuffix(strings.TrimSpace(n.Utf8Text(src)), ";")
				spec = strings.TrimSpace(strings.TrimPrefix(spec, "import"))
				spec = strings.TrimSpace(strings.TrimPrefix(spec, "static"))
				add("import", spec)
			}
		case "c", "cpp":
			if n.Kind() == "preproc_include" {
				if p := n.ChildByFieldName("path"); p != nil {
					add("include", literalText(p, src))
				}
			}
		case "csharp":
			if n.Kind() == "using_directive" {
				add("using", cleanCSharpUsing(n.Utf8Text(src)))
			}
		case "ruby":
			if n.Kind() == "call" {
				method := n.ChildByFieldName("method")
				if method == nil {
					return
				}
				name := method.Utf8Text(src)
				if name != "require" && name != "require_relative" && name != "load" {
					return
				}
				if args := n.ChildByFieldName("arguments"); args != nil {
					if spec := firstStringLiteral(args, src); spec != "" {
						add(name, spec)
					}
				}
			}
		case "php":
			switch n.Kind() {
			case "include_expression", "include_once_expression", "require_expression", "require_once_expression":
				kind := "include"
				if strings.Contains(n.Kind(), "require") {
					kind = "require"
				}
				walkTree(n, func(child *sitter.Node) {
					if isStringNode(child.Kind()) {
						add(kind, literalText(child, src))
					}
				})
			}
		case "bash":
			if n.Kind() == "command" {
				name := n.ChildByFieldName("name")
				if name == nil {
					return
				}
				command := strings.TrimSpace(literalText(name, src))
				if command != "source" && command != "." {
					return
				}
				if arg := n.ChildByFieldName("argument"); arg != nil {
					add("source", literalText(arg, src))
				}
			}
		}
	})
	return refs
}

func declaredMetadata(languageID string, root *sitter.Node, src []byte) (string, []string) {
	var javaPackage string
	csNamespaces := make([]string, 0)
	seenNamespace := make(map[string]bool)

	walkTree(root, func(n *sitter.Node) {
		switch languageID {
		case "java":
			if n.Kind() == "package_declaration" {
				javaPackage = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(n.Utf8Text(src)), "package"), ";"))
			}
		case "csharp":
			if n.Kind() == "namespace_declaration" || n.Kind() == "file_scoped_namespace_declaration" {
				name := csharpNamespaceName(n, src)
				if name != "" && !seenNamespace[name] {
					seenNamespace[name] = true
					csNamespaces = append(csNamespaces, name)
				}
			}
		}
	})
	return javaPackage, csNamespaces
}

func csharpNamespaceName(n *sitter.Node, src []byte) string {
	parts := make([]string, 0, 2)
	for current := n; current != nil; current = current.Parent() {
		if current.Kind() != "namespace_declaration" && current.Kind() != "file_scoped_namespace_declaration" {
			continue
		}
		if name := current.ChildByFieldName("name"); name != nil {
			parts = append([]string{name.Utf8Text(src)}, parts...)
		}
	}
	return strings.Join(parts, ".")
}

func cleanCSharpUsing(text string) string {
	fields := strings.Fields(strings.TrimSuffix(strings.TrimSpace(text), ";"))
	i := 0
	for i < len(fields) && (fields[i] == "global" || fields[i] == "using" || fields[i] == "static") {
		i++
	}
	spec := strings.Join(fields[i:], "")
	if eq := strings.Index(spec, "="); eq >= 0 {
		spec = strings.TrimSpace(spec[eq+1:])
	}
	return spec
}

func walkTree(n *sitter.Node, fn func(*sitter.Node)) {
	fn(n)
	for i := range n.ChildCount() {
		walkTree(n.Child(i), fn)
	}
}

func firstStringLiteral(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	if isStringNode(n.Kind()) {
		return literalText(n, src)
	}
	for i := range n.ChildCount() {
		if value := firstStringLiteral(n.Child(i), src); value != "" {
			return value
		}
	}
	return ""
}

func isStringNode(kind string) bool {
	switch kind {
	case "string", "string_literal", "interpreted_string_literal", "raw_string_literal", "system_lib_string":
		return true
	}
	return false
}

func literalText(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	text := strings.TrimSpace(n.Utf8Text(src))
	if len(text) < 2 {
		return text
	}
	switch {
	case text[0] == '"' && text[len(text)-1] == '"':
		if value, err := strconv.Unquote(text); err == nil {
			return value
		}
		return text[1 : len(text)-1]
	case (text[0] == '\'' || text[0] == '`') && text[len(text)-1] == text[0]:
		return text[1 : len(text)-1]
	case text[0] == '<' && text[len(text)-1] == '>':
		return text[1 : len(text)-1]
	}
	return text
}
