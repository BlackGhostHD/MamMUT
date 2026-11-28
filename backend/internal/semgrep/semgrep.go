package semgrep

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const maxFindings = 200

//go:embed rules.yml
var rulesYAML []byte

// Finding is one Semgrep match.
type Finding struct {
	RuleID    string `json:"rule_id"`
	Message   string `json:"message"`
	Severity  string `json:"severity"`
	Category  string `json:"category"`
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// RuleCount aggregates findings by rule.
type RuleCount struct {
	RuleID   string `json:"rule_id"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
	Count    int    `json:"count"`
}

// Report is the result of a Semgrep run.
type Report struct {
	Available bool        `json:"available" doc:"Whether the Semgrep CLI was found"`
	Error     string      `json:"error,omitempty" doc:"Semgrep invocation or parse failure"`
	Total     int         `json:"total" doc:"All findings before presentation capping"`
	Truncated bool        `json:"truncated" doc:"Whether findings were capped for the UI"`
	Findings  []Finding   `json:"findings" nullable:"false"`
	Rules     []RuleCount `json:"rules" nullable:"false"`
}

type rawResult struct {
	CheckID string `json:"check_id"`
	Path    string `json:"path"`
	Start   struct {
		Line int `json:"line"`
	} `json:"start"`
	End struct {
		Line int `json:"line"`
	} `json:"end"`
	Extra struct {
		Message  string         `json:"message"`
		Severity string         `json:"severity"`
		Metadata map[string]any `json:"metadata"`
	} `json:"extra"`
}

type rawPayload struct {
	Results []rawResult `json:"results"`
	Errors  []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// Run executes the bundled code-smell rules against a checked-out repository.
// Missing tooling or Semgrep failures are reported in the result instead of
// failing the whole analysis.
func Run(ctx context.Context, root string) Report {
	report := Report{
		Findings: []Finding{},
		Rules:    []RuleCount{},
	}

	binary, prefix, err := command()
	if err != nil {
		report.Error = err.Error()
		return report
	}
	report.Available = true

	ruleFile, err := os.CreateTemp("", "mammut-semgrep-*.yml")
	if err != nil {
		report.Error = "could not create Semgrep rules file"
		return report
	}
	defer os.Remove(ruleFile.Name())
	if _, err := ruleFile.Write(rulesYAML); err != nil {
		ruleFile.Close()
		report.Error = "could not write Semgrep rules file"
		return report
	}
	if err := ruleFile.Close(); err != nil {
		report.Error = "could not write Semgrep rules file"
		return report
	}

	args := append(prefix,
		"--config", ruleFile.Name(),
		"--json",
		"--quiet",
		"--metrics=off",
		"--disable-version-check",
		"--timeout", "10",
		".",
	)
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"TMPDIR=" + os.Getenv("TMPDIR"),
		"LANG=" + os.Getenv("LANG"),
		"SEMGREP_SEND_METRICS=off",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var payload rawPayload
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		report.Error = summarizeError(stderr.String(), runErr)
		return report
	}

	ruleCounts := make(map[string]*RuleCount)
	for _, raw := range payload.Results {
		ruleID := normalizeRuleID(raw.CheckID)
		path := filepath.ToSlash(strings.TrimPrefix(raw.Path, "./"))
		category, _ := raw.Extra.Metadata["category"].(string)
		report.Total++
		report.Findings = append(report.Findings, Finding{
			RuleID:    ruleID,
			Message:   raw.Extra.Message,
			Severity:  strings.ToUpper(raw.Extra.Severity),
			Category:  category,
			Path:      path,
			StartLine: raw.Start.Line,
			EndLine:   raw.End.Line,
		})
		count := ruleCounts[ruleID]
		if count == nil {
			count = &RuleCount{
				RuleID:   ruleID,
				Message:  raw.Extra.Message,
				Severity: strings.ToUpper(raw.Extra.Severity),
			}
			ruleCounts[ruleID] = count
		}
		count.Count++
	}

	severityRank := map[string]int{"ERROR": 0, "WARNING": 1, "INFO": 2}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		left, right := report.Findings[i], report.Findings[j]
		if severityRank[left.Severity] != severityRank[right.Severity] {
			return severityRank[left.Severity] < severityRank[right.Severity]
		}
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		return left.StartLine < right.StartLine
	})
	if len(report.Findings) > maxFindings {
		report.Findings = report.Findings[:maxFindings]
		report.Truncated = true
	}

	for _, count := range ruleCounts {
		report.Rules = append(report.Rules, *count)
	}
	sort.Slice(report.Rules, func(i, j int) bool {
		if report.Rules[i].Count == report.Rules[j].Count {
			return report.Rules[i].RuleID < report.Rules[j].RuleID
		}
		return report.Rules[i].Count > report.Rules[j].Count
	})

	if len(payload.Errors) > 0 {
		report.Error = summarizeError(payload.Errors[0].Message, runErr)
	} else if runErr != nil {
		report.Error = summarizeError(stderr.String(), runErr)
	}
	return report
}

func command() (string, []string, error) {
	if binary, err := exec.LookPath("semgrep"); err == nil {
		return binary, nil, nil
	}
	if binary, err := exec.LookPath("uvx"); err == nil {
		return binary, []string{"semgrep"}, nil
	}
	return "", nil, fmt.Errorf("semgrep not found: install semgrep or uvx")
}

func normalizeRuleID(id string) string {
	if index := strings.LastIndex(id, "mammut-"); index >= 0 {
		return "MamMUT-" + id[index+len("mammut-"):]
	}
	return id
}

func summarizeError(stderr string, runErr error) string {
	message := strings.TrimSpace(stderr)
	if message == "" && runErr != nil {
		message = runErr.Error()
	}
	if message == "" {
		message = "Semgrep returned no parsable JSON"
	}
	if len(message) > 400 {
		message = message[:400] + "…"
	}
	return message
}
