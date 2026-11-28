package analyzer

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

var symbolNodeKinds = map[string]bool{
	"class_declaration":             true,
	"abstract_class_declaration":    true,
	"interface_declaration":         true,
	"enum_declaration":              true,
	"record_declaration":            true,
	"annotation_type_declaration":   true,
	"struct_declaration":            true,
	"class_definition":              true,
	"function_definition":           true,
	"function_declaration":          true,
	"method_declaration":            true,
	"function_item":                 true,
	"struct_item":                   true,
	"enum_item":                     true,
	"trait_item":                    true,
	"type_item":                     true,
	"type_declaration":              true,
	"type_alias_declaration":        true,
	"module_definition":             true,
	"class":                         true,
	"module":                        true,
	"method":                        true,
	"struct_specifier":              true,
	"class_specifier":               true,
	"enum_specifier":                true,
	"function_definition_statement": true,
}

// extractSymbols collects top-level-ish declaration names for cluster naming.
func extractSymbols(root *sitter.Node, src []byte) []string {
	symbols := make([]string, 0, 8)
	seen := make(map[string]bool)
	walkTree(root, func(node *sitter.Node) {
		if len(symbols) >= 12 || !symbolNodeKinds[node.Kind()] {
			return
		}
		name := node.ChildByFieldName("name")
		if name == nil && node.Kind() == "type_declaration" {
			for i := uint(0); i < node.NamedChildCount(); i++ {
				child := node.NamedChild(i)
				if child.Kind() == "type_spec" {
					name = child.ChildByFieldName("name")
					if name != nil {
						break
					}
				}
			}
		}
		if name == nil {
			return
		}
		value := strings.TrimSpace(name.Utf8Text(src))
		if value == "" || len(value) > 80 || seen[value] {
			return
		}
		seen[value] = true
		symbols = append(symbols, value)
	})
	return symbols
}
