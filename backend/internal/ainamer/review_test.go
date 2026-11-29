package ainamer

import "testing"

func TestNormalizeReviewPath(t *testing.T) {
	tests := map[string]string{
		"src/main.go":    "src/main.go",
		"src\\main.go":   "src/main.go",
		"src/../main.go": "main.go",
		"./src/main.go":  "src/main.go",
		".":              "",
		"src/":           "",
		"../outside.go":  "",
		"/etc/passwd":    "/etc/passwd",
		"src/main.go:12": "src/main.go:12",
	}
	for input, want := range tests {
		if got := normalizeReviewPath(input); got != want {
			t.Errorf("normalizeReviewPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestReviewEvidenceIndex(t *testing.T) {
	facts := ReviewFacts{
		Findings:    []ReviewFinding{{Path: "src/app.py", Line: 12, EndLine: 18}},
		Hotspots:    []ReviewHotspot{{Path: "src/hot.py"}},
		Cycles:      [][]string{{"src/a.py", "src/b.py"}},
		Communities: []ReviewCluster{{ExamplePath: "src/community.py"}},
	}
	known := reviewEvidenceIndex(facts)
	for _, path := range []string{"src/app.py", "src/hot.py", "src/a.py", "src/b.py", "src/community.py"} {
		if _, ok := known[path]; !ok {
			t.Fatalf("known path %q missing", path)
		}
	}
	if known["src/app.py"].Line != 12 || known["src/app.py"].EndLine != 18 || known["src/app.py"].Kind != "finding" {
		t.Fatalf("finding evidence = %#v", known["src/app.py"])
	}
	if known["src/hot.py"].Kind != "hotspot" || known["src/a.py"].Kind != "cycle" || known["src/community.py"].Kind != "community" {
		t.Fatalf("unexpected evidence kinds: %#v", known)
	}
	if _, ok := known["."]; ok {
		t.Fatal("directory path should not be known")
	}
}

func TestValidateReviewRisksDropsInvalidPaths(t *testing.T) {
	known := map[string]ReviewPath{
		"src/app.py": {Path: "src/app.py", Line: 12, EndLine: 18, Kind: "finding"},
		"src/api.py": {Path: "src/api.py", Kind: "hotspot"},
	}
	risks := validateReviewRisks([]reviewRiskOutput{
		{Title: "valid", Evidence: "12 lines", Paths: []string{"src/app.py", "."}},
		{Title: "directory", Evidence: "bad", Paths: []string{"django/"}},
		{Title: "unknown", Evidence: "bad", Paths: []string{"src/absent.py"}},
		{Title: "second valid", Evidence: "hotspot", Paths: []string{"src/api.py", "src/api.py"}},
		{Title: "third valid", Evidence: "again", Paths: []string{"src/app.py"}},
		{Title: "fourth", Evidence: "capped", Paths: []string{"src/api.py"}},
	}, known)

	if len(risks) != 3 {
		t.Fatalf("validated risks = %d, want 3", len(risks))
	}
	if len(risks[0].Paths) != 1 || risks[0].Paths[0] != "src/app.py" {
		t.Fatalf("first paths = %#v", risks[0].Paths)
	}
	if len(risks[0].EvidencePaths) != 1 || risks[0].EvidencePaths[0].Line != 12 || risks[0].EvidencePaths[0].EndLine != 18 {
		t.Fatalf("first evidence = %#v", risks[0].EvidencePaths)
	}
	if len(risks[1].Paths) != 1 || risks[1].Paths[0] != "src/api.py" {
		t.Fatalf("second paths = %#v (duplicates must collapse)", risks[1].Paths)
	}
	if risks[1].EvidencePaths[0].Kind != "hotspot" {
		t.Fatalf("second evidence = %#v", risks[1].EvidencePaths)
	}
}
