package semgrep

import (
	"reflect"
	"testing"
)

func TestCleanTargets(t *testing.T) {
	targets, size, ok := cleanTargets([]string{
		"./src/main.go",
		"src/main.go",
		"src/pkg/util.go",
	})
	if !ok {
		t.Fatal("cleanTargets rejected safe targets")
	}
	if want := []string{"src/main.go", "src/pkg/util.go"}; !reflect.DeepEqual(targets, want) {
		t.Fatalf("targets = %v, want %v", targets, want)
	}
	if size == 0 {
		t.Fatal("size = 0, want argument bytes")
	}

	if filtered, _, ok := cleanTargets([]string{"src/main.go", "dist/app.min.js", "node_modules/pkg/a.js"}); !ok || !reflect.DeepEqual(filtered, []string{"src/main.go"}) {
		t.Fatalf("ignored targets = %v, ok=%v", filtered, ok)
	}

	for _, unsafe := range []string{"/etc/passwd", "../outside.go", "src/../../outside.go", "src/\x00bad.go"} {
		if _, _, ok := cleanTargets([]string{"src/main.go", unsafe}); ok {
			t.Fatalf("cleanTargets accepted %q", unsafe)
		}
	}
}

func TestSummarizeMergesAndNormalizes(t *testing.T) {
	result := rawResult{
		CheckID: "home.kyson.hackatum.MamMUT.backend.internal.semgrep.mammut-go-fmt-print",
		Path:    "./src/main.go",
	}
	result.Start.Line = 12
	result.End.Line = 12
	result.Extra.Message = "fmt print left in source"
	result.Extra.Severity = "warning"
	result.Extra.Metadata = map[string]any{"category": "code-smell"}

	report := summarize(Report{Findings: []Finding{}, Rules: []RuleCount{}}, []rawResult{result}, "boom")
	if report.Total != 1 || len(report.Findings) != 1 || len(report.Rules) != 1 {
		t.Fatalf("report = %+v, want one merged finding", report)
	}
	finding := report.Findings[0]
	if finding.RuleID != "MamMUT-go-fmt-print" {
		t.Fatalf("rule id = %q", finding.RuleID)
	}
	if finding.Path != "src/main.go" || finding.Severity != "WARNING" || finding.Category != "code-smell" {
		t.Fatalf("finding = %+v", finding)
	}
	if report.Error != "boom" {
		t.Fatalf("error = %q, want boom", report.Error)
	}
}

func TestSummarizeCapsFindings(t *testing.T) {
	results := make([]rawResult, maxFindings+5)
	for index := range results {
		results[index].CheckID = "mammut-todo-marker"
		results[index].Path = "src/file.go"
		results[index].Start.Line = index + 1
	}
	report := summarize(Report{Findings: []Finding{}, Rules: []RuleCount{}}, results, "")
	if report.Total != len(results) {
		t.Fatalf("total = %d, want %d", report.Total, len(results))
	}
	if !report.Truncated || len(report.Findings) != maxFindings {
		t.Fatalf("truncated = %v, findings = %d", report.Truncated, len(report.Findings))
	}
	if report.Rules[0].Count != len(results) {
		t.Fatalf("rule count = %d, want %d", report.Rules[0].Count, len(results))
	}
}
