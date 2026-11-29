package analyzer

import (
	"context"
	"fmt"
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

func TestBuildGraphKeepsFullCommunitiesAndCycles(t *testing.T) {
	const fileCount = maxGraphNodes + 5
	files := make([]*parsedFile, 0, fileCount)
	for i := range fileCount {
		next := (i + 1) % fileCount
		files = append(files, &parsedFile{
			path:         fmt.Sprintf("src/f%d.js", i),
			languageID:   "javascript",
			languageName: "JavaScript",
			imports:      []importRef{{Kind: "import", Spec: fmt.Sprintf("./f%d", next)}},
		})
	}

	graph := buildGraph(t.TempDir(), files)

	if len(graph.Nodes) != maxGraphNodes {
		t.Fatalf("rendered nodes = %d, want %d", len(graph.Nodes), maxGraphNodes)
	}
	if graph.TotalNodes != fileCount {
		t.Fatalf("total nodes = %d, want %d", graph.TotalNodes, fileCount)
	}
	var communityFiles int
	for _, community := range graph.Communities {
		communityFiles += community.Size
		if community.ExamplePath == "" {
			t.Fatalf("community %d has no example path", community.ID)
		}
	}
	if communityFiles != fileCount {
		t.Fatalf("community files = %d, want %d (analysis must not use the 300-node render cap)", communityFiles, fileCount)
	}
	if graph.TotalCycles != 1 {
		t.Fatalf("total cycles = %d, want 1", graph.TotalCycles)
	}
	if len(graph.Cycles) != 1 || graph.Cycles[0].Size != fileCount {
		t.Fatalf("cycles = %#v, want one %d-file cycle", graph.Cycles, fileCount)
	}
}
