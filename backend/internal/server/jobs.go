package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"backend/internal/analyzer"

	"github.com/danielgtaylor/huma/v2"
)

const (
	maxConcurrentJobs = 2
	jobRetention      = 30 * time.Minute
)

var errTooManyJobs = errors.New("too many concurrent analysis jobs")

type jobStartInput struct {
	Body struct {
		RepoURL string `json:"repo_url" required:"true" format:"uri" doc:"Public HTTP(S) URL of a git repository" example:"https://github.com/tree-sitter/tree-sitter-go"`
	}
}

type jobStartBody struct {
	ID string `json:"id" doc:"Job identifier for polling progress"`
}

type jobStartOutput struct {
	Body jobStartBody
}

type jobStatusInput struct {
	ID string `path:"id" doc:"Analysis job identifier"`
}

type jobStatusOutput struct {
	Body AnalyzeJobStatus
}

// AnalyzeJobStatus is the polling response for an asynchronous analysis.
type AnalyzeJobStatus struct {
	ID           string           `json:"id"`
	State        string           `json:"state" enum:"queued,cloning,scanning,parsing,finalizing,complete,error"`
	FilesTotal   int              `json:"files_total" doc:"Supported source files found during scanning"`
	FilesDone    int              `json:"files_done" doc:"Source files processed so far"`
	FilesParsed  int              `json:"files_parsed"`
	FilesSkipped int              `json:"files_skipped"`
	CurrentFile  string           `json:"current_file,omitempty"`
	Result       *analyzer.Result `json:"result,omitempty" doc:"Final analysis, present when state is complete"`
	Error        string           `json:"error,omitempty" doc:"Failure detail, present when state is error"`
}

type analysisJob struct {
	id       string
	state    string
	progress analyzer.Progress
	result   *analyzer.Result
	err      string
	updated  time.Time
}

type jobManager struct {
	mu    sync.Mutex
	jobs  map[string]*analysisJob
	slots chan struct{}
}

func newJobManager() *jobManager {
	return &jobManager{
		jobs:  make(map[string]*analysisJob),
		slots: make(chan struct{}, maxConcurrentJobs),
	}
}

func (m *jobManager) start(_ context.Context, in *jobStartInput) (*jobStartOutput, error) {
	id, err := m.Start(in.Body.RepoURL)
	if err != nil {
		if errors.Is(err, errTooManyJobs) {
			return nil, huma.Error429TooManyRequests("too many analyses are already running")
		}
		return nil, huma.Error500InternalServerError("could not start analysis")
	}
	return &jobStartOutput{Body: jobStartBody{ID: id}}, nil
}

func (m *jobManager) status(_ context.Context, in *jobStatusInput) (*jobStatusOutput, error) {
	snapshot, ok := m.Get(in.ID)
	if !ok {
		return nil, huma.Error404NotFound("analysis job not found")
	}
	return &jobStatusOutput{Body: snapshot}, nil
}

// Start queues an analysis and returns its job ID immediately.
func (m *jobManager) Start(repoURL string) (string, error) {
	m.mu.Lock()
	m.cleanupLocked(time.Now())
	m.mu.Unlock()

	select {
	case m.slots <- struct{}{}:
	default:
		return "", errTooManyJobs
	}

	id, err := newJobID()
	if err != nil {
		<-m.slots
		return "", err
	}

	m.mu.Lock()
	m.jobs[id] = &analysisJob{
		id:      id,
		state:   "queued",
		updated: time.Now(),
	}
	m.mu.Unlock()

	go func() {
		defer func() { <-m.slots }()
		ctx := context.Background()

		result, err := analyzer.AnalyzeWithProgress(ctx, repoURL, func(progress analyzer.Progress) {
			m.update(id, progress)
		})
		if err != nil {
			m.fail(id, err)
			return
		}
		m.complete(id, result)
	}()

	return id, nil
}

// Get returns a copy of the current job state.
func (m *jobManager) Get(id string) (AnalyzeJobStatus, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupLocked(time.Now())

	job, ok := m.jobs[id]
	if !ok {
		return AnalyzeJobStatus{}, false
	}
	return AnalyzeJobStatus{
		ID:           job.id,
		State:        job.state,
		FilesTotal:   job.progress.FilesTotal,
		FilesDone:    job.progress.FilesDone,
		FilesParsed:  job.progress.FilesParsed,
		FilesSkipped: job.progress.FilesSkipped,
		CurrentFile:  job.progress.CurrentFile,
		Result:       job.result,
		Error:        job.err,
	}, true
}

func (m *jobManager) update(id string, progress analyzer.Progress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return
	}
	job.state = progress.Phase
	job.progress = progress
	job.updated = time.Now()
}

func (m *jobManager) complete(id string, result *analyzer.Result) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return
	}
	job.state = "complete"
	job.result = result
	job.updated = time.Now()
}

func (m *jobManager) fail(id string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return
	}
	job.state = "error"
	job.err = analysisErrorMessage(err)
	job.updated = time.Now()
}

func (m *jobManager) cleanupLocked(now time.Time) {
	for id, job := range m.jobs {
		if (job.state == "complete" || job.state == "error") && now.Sub(job.updated) > jobRetention {
			delete(m.jobs, id)
		}
	}
}

func newJobID() (string, error) {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}

func analysisErrorMessage(err error) string {
	var invalidURL *analyzer.InvalidURLError
	var repositoryError *analyzer.RepositoryError
	switch {
	case errors.As(err, &invalidURL):
		return invalidURL.Error()
	case errors.As(err, &repositoryError):
		return repositoryError.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "repository analysis timed out"
	case errors.Is(err, context.Canceled):
		return "repository analysis was canceled"
	default:
		return "repository analysis failed"
	}
}
