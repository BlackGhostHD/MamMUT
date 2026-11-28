package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"backend/internal/analyzer"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

type analyzeInput struct {
	Body struct {
		RepoURL string `json:"repo_url" required:"true" format:"uri" doc:"Public HTTP(S) URL of a git repository" example:"https://github.com/tree-sitter/tree-sitter-go"`
	}
}

type analyzeOutput struct {
	Body analyzer.Result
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
		Description:   "Queues a repository analysis and returns a job ID for progress polling.",
		Tags:          []string{"analysis"},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  8 * 1024,
	}, jobs.start)

	huma.Register(api, huma.Operation{
		OperationID: "get-analysis-job",
		Method:      http.MethodGet,
		Path:        "/api/analyze/jobs/{id}",
		Summary:     "Get analysis job progress",
		Description: "Returns the phase, parsing counters, and final result for an analysis job.",
		Tags:        []string{"analysis"},
	}, jobs.status)

	return mux, api
}

func analyzeRepository(ctx context.Context, in *analyzeInput) (*analyzeOutput, error) {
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
			return nil, huma.Error500InternalServerError("repository analysis failed", err)
		}
	}

	return &analyzeOutput{Body: *result}, nil
}
