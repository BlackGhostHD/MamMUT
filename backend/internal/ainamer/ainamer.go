package ainamer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	endpoint = "https://llm.hackatum.check24.de/api/v1/proxy/openai/auto/v1/chat/completions"
	model    = "deepseek-v4-flash-0731"
)

var ErrNotConfigured = errors.New("AI naming is not configured")

// Cluster is the compact evidence sent to the model.
type Cluster struct {
	ID      int      `json:"id"`
	Label   string   `json:"fallback"`
	Paths   []string `json:"paths"`
	Symbols []string `json:"symbols"`
}

type response struct {
	Names []struct {
		ID    int    `json:"id"`
		Label string `json:"label"`
	} `json:"names"`
}

// Name asks the configured model for concise community names. Only paths and
// declaration names are sent, never source text.
const (
	nameBatchSize     = 8
	nameConcurrency   = 3
	nameBatchAttempts = 3
	nameMaxClusters   = 48
)

// Name labels communities in parallel batches. A partial failure keeps names
// from batches that succeeded; only a total failure is reported.
func Name(ctx context.Context, clusters []Cluster) (map[int]string, error) {
	if len(clusters) == 0 {
		return map[int]string{}, nil
	}
	sort.SliceStable(clusters, func(i, j int) bool {
		return len(clusters[i].Paths) > len(clusters[j].Paths)
	})
	if len(clusters) > nameMaxClusters {
		clusters = clusters[:nameMaxClusters]
	}

	batches := make([][]Cluster, 0, (len(clusters)+nameBatchSize-1)/nameBatchSize)
	for start := 0; start < len(clusters); start += nameBatchSize {
		end := start + nameBatchSize
		if end > len(clusters) {
			end = len(clusters)
		}
		batches = append(batches, clusters[start:end])
	}

	type batchResult struct {
		names map[int]string
		err   error
	}
	results := make(chan batchResult, len(batches))
	sem := make(chan struct{}, nameConcurrency)
	var wg sync.WaitGroup
	for _, batch := range batches {
		wg.Add(1)
		go func(batch []Cluster) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			names, err := nameBatchWithRetry(ctx, batch)
			results <- batchResult{names: names, err: err}
		}(batch)
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	merged := make(map[int]string, len(clusters))
	var firstErr error
	for result := range results {
		for id, name := range result.names {
			merged[id] = name
		}
		if result.err != nil && firstErr == nil {
			firstErr = result.err
		}
	}
	if len(merged) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("AI response contained no names")
	}
	return merged, nil
}

func nameBatchWithRetry(ctx context.Context, clusters []Cluster) (map[int]string, error) {
	var lastErr error
	for attempt := 0; attempt < nameBatchAttempts; attempt++ {
		names, err := nameBatch(ctx, clusters)
		if err == nil && len(names) > 0 {
			return names, nil
		}
		lastErr = err
		if errors.Is(err, ErrNotConfigured) || ctx.Err() != nil {
			return nil, lastErr
		}
		if attempt+1 < nameBatchAttempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 400 * time.Millisecond):
			}
		}
	}
	return nil, lastErr
}

func nameBatch(ctx context.Context, clusters []Cluster) (map[int]string, error) {
	key := os.Getenv("CHECK24")
	if key == "" {
		key = os.Getenv("MAMMUT_AI_API_KEY")
	}
	if key == "" {
		key = os.Getenv("LLM_API_KEY")
	}
	if key == "" {
		return nil, ErrNotConfigured
	}
	if len(clusters) == 0 {
		return map[int]string{}, nil
	}

	sort.SliceStable(clusters, func(i, j int) bool {
		return len(clusters[i].Paths) > len(clusters[j].Paths)
	})
	if len(clusters) > 15 {
		clusters = clusters[:15]
	}
	for i := range clusters {
		if len(clusters[i].Paths) > 4 {
			clusters[i].Paths = clusters[i].Paths[:4]
		}
		if len(clusters[i].Symbols) > 6 {
			clusters[i].Symbols = clusters[i].Symbols[:6]
		}
	}

	input, err := json.Marshal(clusters)
	if err != nil {
		return nil, err
	}
	prompt := fmt.Sprintf(`You name software architecture communities.

For each community, use only its file paths and declaration names. Give a concise name of 2-5 words (max 42 characters) describing the shared responsibility. Do not use generic names like "Misc" or "Utilities" unless the evidence says so. Avoid repeating the directory path.

Return strictly this JSON shape and nothing else:
{"names":[{"id":0,"label":"..."}]}

Communities:
%s`, input)

	body := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "You label codebase communities from supplied facts. Return compact JSON only.",
			},
			{"role": "user", "content": prompt},
		},
		"temperature":      0,
		"max_tokens":       3000,
		"reasoning_effort": "minimal",
		"stream":           false,
		"response_format":  map[string]any{"type": "json_object"},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	requestCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AI request failed: %w", err)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("AI request returned %s", resp.Status)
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
		return nil, fmt.Errorf("decode AI response: %w", err)
	}
	if completion.Error != nil {
		return nil, errors.New(completion.Error.Message)
	}
	if len(completion.Choices) == 0 {
		return nil, errors.New("AI response had no choices")
	}

	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	content = stripCodeFence(content)
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		snippet := content
		if len(snippet) > 240 {
			snippet = snippet[:240]
		}
		return nil, fmt.Errorf("AI response did not contain cluster JSON (finish=%s, content=%q)", completion.Choices[0].FinishReason, snippet)
	}
	var parsed response
	if err := json.Unmarshal([]byte(content[start:end+1]), &parsed); err != nil {
		return nil, fmt.Errorf("decode cluster JSON: %w", err)
	}
	names := make(map[int]string, len(parsed.Names))
	for _, name := range parsed.Names {
		label := strings.TrimSpace(name.Label)
		if label == "" {
			continue
		}
		if len(label) > 60 {
			label = label[:60]
		}
		names[name.ID] = label
	}
	if len(names) == 0 {
		return nil, errors.New("AI response contained no names")
	}
	return names, nil
}

func stripCodeFence(content string) string {
	if !strings.HasPrefix(content, "```") {
		return content
	}
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimPrefix(content, "json")
	content = strings.TrimPrefix(content, "JSON")
	if index := strings.LastIndex(content, "```"); index >= 0 {
		content = content[:index]
	}
	return strings.TrimSpace(content)
}
