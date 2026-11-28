package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"backend/internal/ainamer"
	"backend/internal/analyzer"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/danielgtaylor/huma/v2/sse"
)

type analyzeInput struct {
	Body struct {
		RepoURL string `json:"repo_url" required:"true" format:"uri" doc:"Public HTTP(S) URL of a git repository" example:"https://github.com/tree-sitter/tree-sitter-go"`
	}
}

type analyzeOutput struct {
	Body analyzer.Result
}

type reviewInput struct {
	Body ainamer.ReviewFacts
}

type reviewOutput struct {
	Body ainamer.AIReview
}

// New builds the Huma API on top of the standard library ServeMux.
func New() (http.Handler, huma.API) {
	mux := http.NewServeMux()
	config := huma.DefaultConfig("MamMUT API", "0.1.0")
	config.OpenAPIPath = "/openapi"
	config.DocsPath = "/docs"
	config.Servers = []*huma.Server{{URL: "/"}}

	api := humago.New(mux, config)
	jobs := newJobManager()
	memes := newMemeCache()

	huma.Register(api, huma.Operation{
		OperationID:   "analyze-repository",
		Method:        http.MethodPost,
		Path:          "/api/analyze",
		Summary:       "Clone and parse a git repository",
		Description:   "Downloads a public git repository, parses supported source files with tree-sitter, and returns per-language and per-file statistics.",
		Tags:          []string{"analysis"},
		DefaultStatus: http.StatusOK,
		MaxBodyBytes:  8 * 1024,
	}, analyzeRepository)

	huma.Register(api, huma.Operation{
		OperationID:   "start-analysis-job",
		Method:        http.MethodPost,
		Path:          "/api/analyze/jobs",
		Summary:       "Start an asynchronous repository analysis",
		Description:   "Queues a repository analysis and returns a job ID for the SSE progress stream.",
		Tags:          []string{"analysis"},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  8 * 1024,
	}, jobs.start)

	huma.Register(api, huma.Operation{
		OperationID: "get-analysis-job",
		Method:      http.MethodGet,
		Path:        "/api/analyze/jobs/{id}",
		Summary:     "Get analysis job status",
		Description: "Returns the phase, parsing counters, and final result for an analysis job.",
		Tags:        []string{"analysis"},
	}, jobs.status)

	sse.Register(api, huma.Operation{
		OperationID: "stream-analysis-job",
		Method:      http.MethodGet,
		Path:        "/api/analyze/jobs/{id}/events",
		Summary:     "Stream analysis job progress",
		Description: "Streams status events for a job until it completes or fails.",
		Tags:        []string{"analysis"},
	}, map[string]any{"status": AnalyzeJobStatus{}}, jobs.stream)

	huma.Register(api, huma.Operation{
		OperationID:  "review-analysis",
		Method:       http.MethodPost,
		Path:         "/api/analyze/review",
		Summary:      "Ask the model for an evidence-backed architecture review",
		Description:  "Generates a short assessment from deterministic analysis facts. No source text is sent.",
		Tags:         []string{"analysis"},
		MaxBodyBytes: 256 * 1024,
	}, reviewAnalysis)

	registerMemes(api, memes)

	return mux, api
}

func reviewAnalysis(ctx context.Context, in *reviewInput) (*reviewOutput, error) {
	select {
	case analysisGate <- struct{}{}:
		defer func() { <-analysisGate }()
	default:
		return nil, huma.Error429TooManyRequests("too many analyses are already running")
	}
	review := ainamer.Review(ctx, in.Body)
	if !review.Available {
		return nil, huma.Error503ServiceUnavailable(review.Error)
	}
	return &reviewOutput{Body: review}, nil
}

func analyzeRepository(ctx context.Context, in *analyzeInput) (*analyzeOutput, error) {
	select {
	case analysisGate <- struct{}{}:
		defer func() { <-analysisGate }()
	default:
		return nil, huma.Error429TooManyRequests("too many analyses are already running")
	}

	analyzeCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	result, err := analyzer.Analyze(analyzeCtx, in.Body.RepoURL)
	if err != nil {
		var invalidURL *analyzer.InvalidURLError
		var repoErr *analyzer.RepositoryError
		switch {
		case errors.As(err, &invalidURL):
			return nil, huma.Error400BadRequest(invalidURL.Error())
		case errors.As(err, &repoErr):
			if repoErr.Timeout {
				return nil, huma.Error504GatewayTimeout(repoErr.Error())
			}
			return nil, huma.Error422UnprocessableEntity(repoErr.Error())
		case errors.Is(err, context.DeadlineExceeded):
			return nil, huma.Error504GatewayTimeout("repository analysis timed out")
		case errors.Is(err, context.Canceled):
			return nil, huma.Error408RequestTimeout("repository analysis was canceled")
		default:
			return nil, huma.Error500InternalServerError("repository analysis failed")
		}
	}

	return &analyzeOutput{Body: *result}, nil
}
