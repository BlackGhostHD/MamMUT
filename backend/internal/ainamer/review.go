package ainamer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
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
	LintRules     []ReviewRule    `json:"lint_rules"`
	Hotspots      []ReviewHotspot `json:"hotspots"`
	Communities   []ReviewCluster `json:"communities"`
	Cycles        [][]string      `json:"cycles"`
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
	Label    string  `json:"label"`
	Size     int     `json:"size"`
	Cohesion float64 `json:"cohesion"`
	External int     `json:"external_edges"`
}

type ReviewRisk struct {
	Title    string   `json:"title"`
	Evidence string   `json:"evidence"`
	Paths    []string `json:"paths" nullable:"false"`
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
- Each risk must cite concrete evidence (numbers, coupling, cycles, hotspots, lint counts).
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
		Summary string `json:"summary"`
		Risks   []struct {
			Title    string   `json:"title"`
			Evidence string   `json:"evidence"`
			Paths    []string `json:"paths"`
		} `json:"risks"`
	}
	if err := json.Unmarshal([]byte(content[start:end+1]), &parsed); err != nil {
		result.Error = "could not decode review JSON: " + err.Error()
		return result
	}
	result.Summary = strings.TrimSpace(parsed.Summary)
	for _, risk := range parsed.Risks {
		if len(result.Risks) >= 3 {
			break
		}
		title := strings.TrimSpace(risk.Title)
		evidence := strings.TrimSpace(risk.Evidence)
		if title == "" || evidence == "" {
			continue
		}
		paths := make([]string, 0, len(risk.Paths))
		for _, path := range risk.Paths {
			if path = strings.TrimSpace(path); path != "" {
				paths = append(paths, path)
			}
		}
		result.Risks = append(result.Risks, ReviewRisk{
			Title:    title,
			Evidence: evidence,
			Paths:    paths,
		})
	}
	if result.Summary == "" && len(result.Risks) == 0 {
		result.Error = "AI response contained no assessment"
	}
	return result
}
