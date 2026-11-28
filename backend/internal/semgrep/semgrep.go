package semgrep

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const (
	maxFindings = 200

	// maxTargetArgBytes bounds the paths handed to Semgrep. ARG_MAX is
	// larger, but staying well below it leaves room for the wrapper, the
	// rules file, and the rest of the command.
	maxTargetArgBytes  = 128 << 10
	maxSemgrepJobs     = 8
	scanTimeoutSeconds = 3
)

//go:embed rules.yml
var rulesYAML []byte

// excludedDirs mirrors the analyzer's directory skips. Semgrep already
// respects .gitignore and .semgrepignore, but generated and vendored trees
// still add walk and parse time on repositories with missing ignore files.
var excludedDirs = []string{
	".git", "node_modules", "vendor", "dist", "build", "target",
	"third_party", "__pycache__", ".venv", "venv", ".tox",
	".mypy_cache", ".gradle", ".next", "generated", "tree_sitter",
}

// excludedFiles keeps fallback repository scans away from generated and
// minified sources. Explicit target lists are filtered by isIgnoredTarget
// before they reach Semgrep.
var excludedFiles = []string{
	"*.min.js", "*.min.css", "*.min.mjs", "*.min.cjs",
	"*.pb.go", "*.g.cs", "*.designer.cs",
}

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

// Progress reports real Semgrep target progress. Done counts target files in
// completed batches, never files that have only been queued.
type Progress struct {
	Done    int
	Total   int
	Current string
}

// ProgressFunc receives progress updates synchronously from the goroutine that
// called Run; each update reports a batch that has actually finished.
type ProgressFunc func(Progress)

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
	Paths struct {
		Scanned []string `json:"scanned"`
	} `json:"paths"`
}

type invocation struct {
	payload rawPayload
	err     string
}

// Run executes the bundled code-smell rules against a checked-out repository.
// Relative target paths are scanned directly when they fit in a safe argv
// budget; otherwise the repository is scanned with generated directories
// excluded. Missing tooling or Semgrep failures are reported in the result
// instead of failing the whole analysis.
func Run(ctx context.Context, root string, targets []string, progress ProgressFunc) Report {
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

	ruleFile, err := writeRulesFile()
	if err != nil {
		report.Error = err.Error()
		return report
	}
	defer os.Remove(ruleFile)

	jobs := semgrepJobs()
	cleaned, argBytes, safe := cleanTargets(targets)
	if len(targets) == 0 || !safe || (len(cleaned) > 0 && argBytes > maxTargetArgBytes) {
		emit(progress, Progress{Current: "scanning repository"})
		outcome := runInvocation(ctx, root, binary, prefix, ruleFile, jobs, nil)
		scanned := len(outcome.payload.Paths.Scanned)
		emit(progress, Progress{
			Done:    scanned,
			Total:   scanned,
			Current: "repository scan complete",
		})
		return summarize(report, outcome.payload.Results, outcome.err)
	}

	if len(cleaned) == 0 {
		emit(progress, Progress{Current: "no lintable targets"})
		return summarize(report, nil, "")
	}

	emit(progress, Progress{
		Total:   len(cleaned),
		Current: fmt.Sprintf("scanning %d files", len(cleaned)),
	})
	outcome := runInvocation(ctx, root, binary, prefix, ruleFile, jobs, cleaned)
	emit(progress, Progress{
		Done:    len(cleaned),
		Total:   len(cleaned),
		Current: "scan complete",
	})
	return summarize(report, outcome.payload.Results, outcome.err)
}

// summarize turns raw Semgrep matches into the stable Report shape. It is
// shared by target batches and whole-repository fallback scans so results are
// merged exactly once, after every invocation has finished.
func summarize(report Report, results []rawResult, runErr string) Report {
	ruleCounts := make(map[string]*RuleCount)
	for _, raw := range results {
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

	report.Error = runErr
	return report
}

// runInvocation executes Semgrep for one target batch (or for the whole
// repository when targets is empty) and returns its parsed JSON payload.
func runInvocation(ctx context.Context, root, binary string, prefix []string, ruleFile string, jobs int, targets []string) invocation {
	args := append([]string{}, prefix...)
	args = append(args,
		"--config", ruleFile,
		"--json",
		"--quiet",
		"--metrics=off",
		"--disable-version-check",
		"--timeout", strconv.Itoa(scanTimeoutSeconds),
		"--jobs", strconv.Itoa(jobs),
	)
	if len(targets) == 0 {
		for _, dir := range excludedDirs {
			args = append(args, "--exclude", dir)
		}
		for _, file := range excludedFiles {
			args = append(args, "--exclude", file)
		}
		args = append(args, ".")
	} else {
		// "./" keeps a file whose name starts with "-" from being read as a flag.
		for _, target := range targets {
			args = append(args, "./"+target)
		}
	}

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
		return invocation{err: summarizeError(stderr.String(), runErr)}
	}
	message := ""
	if len(payload.Errors) > 0 {
		message = fmt.Sprintf("Semgrep skipped %d file(s) with unsupported syntax", len(payload.Errors))
	} else if runErr != nil {
		message = summarizeError(stderr.String(), runErr)
	}
	return invocation{payload: payload, err: message}
}

func writeRulesFile() (string, error) {
	file, err := os.CreateTemp("", "mammut-semgrep-*.yml")
	if err != nil {
		return "", errors.New("could not create Semgrep rules file")
	}
	name := file.Name()
	if _, err := file.Write(rulesYAML); err != nil {
		file.Close()
		os.Remove(name)
		return "", errors.New("could not write Semgrep rules file")
	}
	if err := file.Close(); err != nil {
		os.Remove(name)
		return "", errors.New("could not write Semgrep rules file")
	}
	return name, nil
}

// cleanTargets normalizes analyzer-relative paths and rejects anything that
// could escape the repository root. Duplicates are removed so batches never
// scan the same file twice.
func cleanTargets(targets []string) ([]string, int, bool) {
	cleaned := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	total := 0
	for _, target := range targets {
		target = filepath.ToSlash(target)
		if target == "" {
			continue
		}
		cleanedPath := path.Clean(strings.TrimPrefix(target, "./"))
		if isIgnoredTarget(cleanedPath) {
			continue
		}
		if cleanedPath == "." || cleanedPath == ".." ||
			strings.HasPrefix(cleanedPath, "../") ||
			path.IsAbs(cleanedPath) ||
			strings.ContainsRune(cleanedPath, 0) {
			return nil, 0, false
		}
		if _, ok := seen[cleanedPath]; ok {
			continue
		}
		seen[cleanedPath] = struct{}{}
		cleaned = append(cleaned, cleanedPath)
		total += len(cleanedPath) + 3 // "./" prefix and an argument separator
	}
	return cleaned, total, true
}

func isIgnoredTarget(target string) bool {
	lower := strings.ToLower(target)
	for _, part := range strings.Split(lower, "/") {
		switch part {
		case ".git", "node_modules", "vendor", "dist", "build", "target", "third_party",
			"__pycache__", ".venv", "venv", ".tox", ".mypy_cache", ".gradle", ".next":
			return true
		}
	}
	return strings.Contains(lower, ".min.") ||
		strings.HasSuffix(lower, ".pb.go") ||
		strings.HasSuffix(lower, ".g.cs") ||
		strings.HasSuffix(lower, ".designer.cs")
}

func semgrepJobs() int {
	jobs := runtime.NumCPU()
	if jobs > maxSemgrepJobs {
		jobs = maxSemgrepJobs
	}
	if jobs < 1 {
		jobs = 1
	}
	return jobs
}

func emit(progress ProgressFunc, update Progress) {
	if progress != nil {
		progress(update)
	}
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
