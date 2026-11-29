package ainamer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

// ReviewFacts is the deterministic evidence sent to the model for judgment.
// No source text is included.
type ReviewFacts struct {
	RepoURL       string          `json:"repo_url"`
	Commit        string          `json:"commit"`
	FilesParsed   int             `json:"files_parsed"`
	TotalLines    int64           `json:"total_lines"`
	ErrorNodes    int64           `json:"error_nodes"`
	Languages     []string        `json:"languages"`
	BeforeCommits int             `json:"before_commits"`
	BeforeFiles   int             `json:"before_files"`
	AfterCommits  int             `json:"after_commits"`
	AfterFiles    int             `json:"after_files"`
	LintTotal     int             `json:"lint_total"`
	LintErrors    int             `json:"lint_errors"`
	LintRules     []ReviewRule    `json:"lint_rules"`
	Findings      []ReviewFinding `json:"findings"`
	Hotspots      []ReviewHotspot `json:"hotspots"`
	Communities   []ReviewCluster `json:"communities"`
	Cycles        [][]string      `json:"cycles"`
}

type ReviewFinding struct {
	RuleID   string `json:"rule_id"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
	Category string `json:"category,omitempty"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	EndLine  int    `json:"end_line,omitempty"`
}

type ReviewRule struct {
	RuleID   string `json:"rule_id"`
	Count    int    `json:"count"`
	Severity string `json:"severity"`
}

type ReviewHotspot struct {
	Path    string `json:"path"`
	Commits int    `json:"commits"`
	Before  int    `json:"before"`
	After   int    `json:"after"`
}

type ReviewCluster struct {
	Label       string  `json:"label"`
	Size        int     `json:"size"`
	Cohesion    float64 `json:"cohesion"`
	External    int     `json:"external_edges"`
	ExamplePath string  `json:"example_path,omitempty"`
}

type ReviewPath struct {
	Path    string `json:"path"`
	Line    int    `json:"line,omitempty"`
	EndLine int    `json:"end_line,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

type ReviewRisk struct {
	Title         string       `json:"title"`
	Evidence      string       `json:"evidence"`
	Paths         []string     `json:"paths" nullable:"false"`
	EvidencePaths []ReviewPath `json:"evidence_paths" nullable:"false"`
}

type reviewRiskOutput struct {
	Title    string   `json:"title"`
	Evidence string   `json:"evidence"`
	Paths    []string `json:"paths"`
}

type AIReview struct {
	Available bool         `json:"available"`
	Summary   string       `json:"summary"`
	Risks     []ReviewRisk `json:"risks" nullable:"false"`
	Error     string       `json:"error,omitempty"`
}

// Review asks the model for a short, evidence-backed architecture assessment.
func Review(ctx context.Context, facts ReviewFacts) AIReview {
	result := AIReview{Risks: []ReviewRisk{}}
	key := os.Getenv("CHECK24")
	if key == "" {
		key = os.Getenv("MAMMUT_AI_API_KEY")
	}
	if key == "" {
		key = os.Getenv("LLM_API_KEY")
	}
	if key == "" {
		result.Error = ErrNotConfigured.Error()
		return result
	}
	result.Available = true

	payload, err := json.Marshal(facts)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	prompt := fmt.Sprintf(`You are a senior software architect judging a codebase.

Use only the supplied static-analysis facts. Do not invent files, metrics, or behavior. Be concise and actionable.

Return strictly this JSON and nothing else:
{"summary":"2-4 sentence verdict","risks":[{"title":"short risk","evidence":"specific counts/paths from facts","paths":["path"]}]}

Rules:
- Max 3 risks, most important first. Be terse; do not reason step by step.
- Each risk must cite at least one exact path copied from findings[].path, hotspots[].path, cycles[].files, or communities[].example_path.
- Never use a directory, ".", a URL, or any path that is absent from Facts.
- Prefer findings that include a line number; the server attaches line ranges to valid paths.
- Each risk must cite concrete evidence (numbers, coupling, cycles, hotspots, lint counts).
- Copy counts exactly as supplied; do not round, approximate, or reconcile them.
- Do not give generic advice.
- Mention whether the codebase looks healthy, drifting, or risky when facts support it.
- When before/after counts are present, compare them. More activity is not automatically worse.

Facts:
%s`, payload)

	body, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "You judge software architecture only from provided facts. Return compact JSON."},
			{"role": "user", "content": prompt},
		},
		"temperature":      0,
		"max_tokens":       3000,
		"reasoning_effort": "minimal",
		"stream":           false,
		"response_format":  map[string]any{"type": "json_object"},
	})
	if err != nil {
		result.Error = err.Error()
		return result
	}

	requestCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		result.Error = fmt.Sprintf("AI request failed: %v", err)
		return result
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		result.Error = fmt.Sprintf("AI request returned %s", resp.Status)
		return result
	}

	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(responseBody, &completion); err != nil {
		result.Error = "could not decode AI response: " + err.Error()
		return result
	}
	if completion.Error != nil {
		result.Error = completion.Error.Message
		return result
	}
	if len(completion.Choices) == 0 {
		result.Error = "AI response had no choices"
		return result
	}

	content := stripCodeFence(strings.TrimSpace(completion.Choices[0].Message.Content))
	start, end := strings.Index(content, "{"), strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		snippet := content
		if len(snippet) > 240 {
			snippet = snippet[:240]
		}
		result.Error = fmt.Sprintf("AI response did not contain review JSON (finish=%s, content=%q)", completion.Choices[0].FinishReason, snippet)
		return result
	}
	var parsed struct {
		Summary string             `json:"summary"`
		Risks   []reviewRiskOutput `json:"risks"`
	}
	if err := json.Unmarshal([]byte(content[start:end+1]), &parsed); err != nil {
		result.Error = "could not decode review JSON: " + err.Error()
		return result
	}
	result.Summary = strings.TrimSpace(parsed.Summary)
	result.Risks = validateReviewRisks(parsed.Risks, reviewEvidenceIndex(facts))
	if result.Summary == "" && len(result.Risks) == 0 {
		result.Error = "AI response contained no assessment"
	}
	return result
}

func validateReviewRisks(risks []reviewRiskOutput, knownPaths map[string]ReviewPath) []ReviewRisk {
	validated := make([]ReviewRisk, 0, len(risks))
	for _, risk := range risks {
		if len(validated) >= 3 {
			break
		}
		title := strings.TrimSpace(risk.Title)
		evidence := strings.TrimSpace(risk.Evidence)
		if title == "" || evidence == "" {
			continue
		}
		validEvidence := make([]ReviewPath, 0, len(risk.Paths))
		paths := make([]string, 0, len(risk.Paths))
		seen := make(map[string]bool, len(risk.Paths))
		for _, rawPath := range risk.Paths {
			cleaned := normalizeReviewPath(rawPath)
			if cleaned == "" || seen[cleaned] {
				continue
			}
			known, ok := knownPaths[cleaned]
			if !ok {
				continue
			}
			seen[cleaned] = true
			validEvidence = append(validEvidence, known)
			paths = append(paths, cleaned)
		}
		if len(validEvidence) == 0 {
			continue
		}
		validated = append(validated, ReviewRisk{
			Title:         title,
			Evidence:      evidence,
			Paths:         paths,
			EvidencePaths: validEvidence,
		})
	}
	return validated
}

// reviewEvidenceIndex maps every path the model is allowed to cite to the
// deterministic line range we can attach to it. The model never supplies
// paths that are not in this map.
func reviewEvidenceIndex(facts ReviewFacts) map[string]ReviewPath {
	known := make(map[string]ReviewPath)
	add := func(rawPath string, line, endLine int, kind string) {
		cleaned := normalizeReviewPath(rawPath)
		if cleaned == "" {
			return
		}
		if _, exists := known[cleaned]; exists {
			return
		}
		known[cleaned] = ReviewPath{Path: cleaned, Line: line, EndLine: endLine, Kind: kind}
	}
	for _, finding := range facts.Findings {
		add(finding.Path, finding.Line, finding.EndLine, "finding")
	}
	for _, hotspot := range facts.Hotspots {
		add(hotspot.Path, 0, 0, "hotspot")
	}
	for _, cycle := range facts.Cycles {
		for _, file := range cycle {
			add(file, 0, 0, "cycle")
		}
	}
	for _, community := range facts.Communities {
		add(community.ExamplePath, 0, 0, "community")
	}
	return known
}

func normalizeReviewPath(rawPath string) string {
	cleaned := strings.TrimSpace(strings.ReplaceAll(rawPath, "\\", "/"))
	if cleaned == "" || strings.HasSuffix(cleaned, "/") {
		return ""
	}
	cleaned = path.Clean(cleaned)
	if cleaned == "." || cleaned == "/" || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return ""
	}
	return cleaned
}
