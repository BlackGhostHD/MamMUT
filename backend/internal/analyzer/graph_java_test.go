package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestJavaImportGraph(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"src/main/java/com/example/app/Main.java": `package com.example.app;
import com.example.model.User;
public class Main { User user; }
`,
		"src/main/java/com/example/model/User.java": `package com.example.model;
public class User {}
`,
		"src/main/java/com/example/model/Post.java": `package com.example.model;
import com.example.app.Main;
public class Post { Main main; }
`,
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	result := &Result{Languages: []LanguageStats{}, Files: []FileStats{}}
	candidates, err := collectSourceFiles(context.Background(), root, result)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _, err := parseSourceFiles(context.Background(), result, candidates, nil)
	if err != nil {
		t.Fatal(err)
	}
	graph := buildGraph(root, parsed)

	if len(graph.Nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(graph.Nodes))
	}
	if len(graph.Edges) != 2 {
		t.Fatalf("edges = %d, want 2", len(graph.Edges))
	}
	for _, node := range graph.Nodes {
		if node.Language != "Java" {
			t.Fatalf("node %s language = %q, want Java", node.ID, node.Language)
		}
	}
}
