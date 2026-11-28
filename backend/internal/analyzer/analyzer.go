package analyzer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"backend/internal/history"
	"backend/internal/semgrep"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

const (
	maxCloneDuration = 5 * time.Minute
	maxFileDetails   = 200
)

// Result is the summary returned to API clients.
type Result struct {
	RepoURL           string                `json:"repo_url" doc:"Repository that was analyzed"`
	Commit            string                `json:"commit" doc:"Commit SHA that was checked out"`
	FilesVisited      int                   `json:"files_visited" doc:"Regular files encountered while walking the repository"`
	FilesParsed       int                   `json:"files_parsed" doc:"Files parsed with tree-sitter"`
	FilesSkipped      int                   `json:"files_skipped" doc:"Files skipped because of their extension or content"`
	TotalLines        int64                 `json:"total_lines" doc:"Lines in parsed source files"`
	TotalBytes        int64                 `json:"total_bytes" doc:"Bytes in parsed source files"`
	TotalNodes        int64                 `json:"total_nodes" doc:"Tree-sitter nodes across parsed files"`
	ErrorNodes        int64                 `json:"error_nodes" doc:"Tree-sitter ERROR or MISSING nodes across parsed files"`
	Languages         []LanguageStats       `json:"languages" nullable:"false" doc:"Per-language totals, sorted by lines"`
	Files             []FileStats           `json:"files" nullable:"false" doc:"Largest parsed files by node count"`
	FileListTruncated bool                  `json:"file_list_truncated" doc:"Whether the per-file list was capped at 200 rows"`
	Lint              semgrep.Report        `json:"lint" nullable:"false" doc:"Semgrep code-smell findings"`
	History           history.HistoryReport `json:"history" nullable:"false" doc:"Commit history, hotspots, and co-change coupling"`
	Graph             Graph                 `json:"graph" nullable:"false" doc:"File-level import graph with Louvain communities and coupling metrics"`
	DurationMS        int64                 `json:"duration_ms" doc:"Time spent cloning and parsing, in milliseconds"`
}

// LanguageStats aggregates parse results for one grammar.
type LanguageStats struct {
	ID         string `json:"id" doc:"Stable language identifier"`
	Name       string `json:"name" doc:"Human-readable language name"`
	Files      int    `json:"files"`
	Lines      int64  `json:"lines"`
	Bytes      int64  `json:"bytes"`
	Nodes      int64  `json:"nodes"`
	ErrorNodes int64  `json:"error_nodes"`
}

// FileStats describes one parsed file.
type FileStats struct {
	Path       string `json:"path" doc:"Path relative to the repository root"`
	Language   string `json:"language" doc:"Human-readable language name"`
	Lines      int64  `json:"lines"`
	Bytes      int64  `json:"bytes"`
	Nodes      int64  `json:"nodes"`
	ErrorNodes int64  `json:"error_nodes"`
}

// Progress reports analyzer phases and parsing counts to a job runner.
type Progress struct {
	Phase        string
	FilesTotal   int
	FilesDone    int
	FilesParsed  int
	FilesSkipped int
	CurrentFile  string
}

// ProgressFunc receives progress updates. It may be called from a worker goroutine.
type ProgressFunc func(Progress)

// InvalidURLError marks repository URLs that are malformed or unsafe to fetch.
type InvalidURLError struct {
	Reason string
}

func (e *InvalidURLError) Error() string { return e.Reason }

// RepositoryError marks failures while fetching a remote repository.
type RepositoryError struct {
	Reason  string
	Timeout bool
}

func (e *RepositoryError) Error() string { return e.Reason }

// Analyze clones a public git repository over HTTP(S) and parses every
// supported source file with tree-sitter. The clone is removed before return.
func Analyze(ctx context.Context, repoURL string) (*Result, error) {
	return AnalyzeWithProgress(ctx, repoURL, nil)
}

// AnalyzeWithProgress is Analyze with phase and per-file progress callbacks.
func AnalyzeWithProgress(ctx context.Context, repoURL string, progress ProgressFunc) (*Result, error) {
	start := time.Now()
	report := func(update Progress) {
		if progress != nil {
			progress(update)
		}
	}

	if err := validateRepoURL(ctx, repoURL); err != nil {
		return nil, &InvalidURLError{Reason: err.Error()}
	}

	report(Progress{Phase: "cloning"})
	dir, err := os.MkdirTemp("", "mammut-repo-")
	if err != nil {
		return nil, fmt.Errorf("create temporary directory: %w", err)
	}
	defer os.RemoveAll(dir)

	if err := cloneRepository(ctx, repoURL, dir); err != nil {
		return nil, err
	}

	commit, err := gitOutput(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, &RepositoryError{Reason: "could not read repository HEAD: " + err.Error()}
	}

	result := &Result{
		RepoURL:   repoURL,
		Commit:    commit,
		Languages: []LanguageStats{},
		Files:     []FileStats{},
	}

	report(Progress{Phase: "scanning"})
	candidates, err := collectSourceFiles(ctx, dir, result)
	if err != nil {
		return nil, err
	}

	parsedFiles, parseSkipped, err := parseSourceFiles(ctx, result, candidates, report)
	if err != nil {
		return nil, err
	}

	paths := make([]string, 0, len(parsedFiles))
	for _, file := range parsedFiles {
		paths = append(paths, file.path)
	}
	report(Progress{
		Phase:        "history",
		FilesTotal:   len(candidates),
		FilesDone:    len(candidates),
		FilesParsed:  result.FilesParsed,
		FilesSkipped: parseSkipped,
	})
	result.History = history.Analyze(ctx, dir, paths)

	report(Progress{
		Phase:        "linting",
		FilesTotal:   len(candidates),
		FilesDone:    len(candidates),
		FilesParsed:  result.FilesParsed,
		FilesSkipped: parseSkipped,
	})
	result.Lint = semgrep.Run(ctx, dir)

	report(Progress{
		Phase:        "graphing",
		FilesTotal:   len(candidates),
		FilesDone:    len(candidates),
		FilesParsed:  result.FilesParsed,
		FilesSkipped: parseSkipped,
	})
	result.Graph = buildGraph(dir, parsedFiles)

	report(Progress{
		Phase:        "naming",
		FilesTotal:   len(candidates),
		FilesDone:    len(candidates),
		FilesParsed:  result.FilesParsed,
		FilesSkipped: parseSkipped,
	})
	nameCommunities(ctx, &result.Graph)

	report(Progress{
		Phase:        "finalizing",
		FilesTotal:   len(candidates),
		FilesDone:    len(candidates),
		FilesParsed:  result.FilesParsed,
		FilesSkipped: parseSkipped,
	})

	sort.Slice(result.Languages, func(i, j int) bool {
		if result.Languages[i].Lines == result.Languages[j].Lines {
			return result.Languages[i].Files > result.Languages[j].Files
		}
		return result.Languages[i].Lines > result.Languages[j].Lines
	})
	sort.Slice(result.Files, func(i, j int) bool {
		if result.Files[i].Nodes == result.Files[j].Nodes {
			return result.Files[i].Path < result.Files[j].Path
		}
		return result.Files[i].Nodes > result.Files[j].Nodes
	})
	if len(result.Files) > maxFileDetails {
		result.Files = result.Files[:maxFileDetails]
		result.FileListTruncated = true
	}
	result.DurationMS = time.Since(start).Milliseconds()
	return result, nil
}

func validateRepoURL(ctx context.Context, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return errors.New("repository URL is not a valid URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("repository URL must use http or https")
	}
	if u.User != nil {
		return errors.New("repository URL must not contain credentials")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("repository URL is missing a host")
	}
	if strings.Trim(u.Path, "/") == "" {
		return errors.New("repository URL is missing a repository path")
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve repository host %q: %w", host, err)
	}
	for _, addr := range ips {
		if !isPublicAddress(addr.IP) {
			return fmt.Errorf("repository host %q resolves to a non-public address", host)
		}
	}
	return nil
}

func isPublicAddress(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	// IPv4 carrier-grade NAT and this-network ranges are not covered by IsPrivate.
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 0 || (v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) {
			return false
		}
	}
	return true
}

func cloneRepository(ctx context.Context, repoURL, dir string) error {
	cloneCtx, cancel := context.WithTimeout(ctx, maxCloneDuration)
	defer cancel()

	cmd := exec.CommandContext(cloneCtx, "git", "clone",
		"--filter=blob:none", "--shallow-since=2024-01-01", "--single-branch", "--no-tags", "--quiet", "--", repoURL, dir)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_LFS_SKIP_SMUDGE=1")
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if cloneCtx.Err() == context.DeadlineExceeded {
			return &RepositoryError{Reason: "repository clone timed out", Timeout: true}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if strings.Contains(msg, "could not read Username") ||
			strings.Contains(msg, "terminal prompts disabled") ||
			strings.Contains(msg, "Authentication failed") {
			return &RepositoryError{Reason: "could not clone repository: repository not found or requires authentication"}
		}
		return &RepositoryError{Reason: "could not clone repository: " + truncate(msg, 400)}
	}
	return nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmdArgs := append([]string{"-C", dir}, args...)
	out, err := exec.CommandContext(ctx, "git", cmdArgs...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

type sourceFile struct {
	path    string
	rel     string
	grammar *grammar
}

func collectSourceFiles(ctx context.Context, root string, result *Result) ([]sourceFile, error) {
	files := make([]sourceFile, 0)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && shouldSkipDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		result.FilesVisited++

		if isTemplatePath(path) {
			result.FilesSkipped++
			return nil
		}

		g, ok := grammarForPath(path)
		if !ok {
			result.FilesSkipped++
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		files = append(files, sourceFile{
			path:    path,
			rel:     filepath.ToSlash(rel),
			grammar: g,
		})
		return nil
	})
	return files, err
}

func parseSourceFiles(ctx context.Context, result *Result, files []sourceFile, progress ProgressFunc) ([]*parsedFile, int, error) {
	parser := sitter.NewParser()
	defer parser.Close()

	currentGrammar := ""
	languages := make(map[string]*LanguageStats)
	parsedFiles := make([]*parsedFile, 0)
	parseSkipped := 0

	parseOne := func(file sourceFile) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := os.ReadFile(file.path)
		if err != nil || isBinary(data) || isTemplateContent(data) {
			result.FilesSkipped++
			parseSkipped++
			return nil
		}
		if currentGrammar != file.grammar.id {
			if err := parser.SetLanguage(file.grammar.sitter); err != nil {
				result.FilesSkipped++
				parseSkipped++
				return nil
			}
			currentGrammar = file.grammar.id
		}

		tree := parseSource(ctx, parser, data)
		if tree == nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			result.FilesSkipped++
			parseSkipped++
			return nil
		}
		nodes, errorNodes := countNodes(tree.RootNode())
		imports := extractImports(file.grammar.id, tree.RootNode(), data)
		javaPackage, csNamespaces := declaredMetadata(file.grammar.id, tree.RootNode(), data)
		symbols := extractSymbols(tree.RootNode(), data)
		tree.Close()

		lines := countLines(data)
		result.FilesParsed++
		result.TotalLines += lines
		result.TotalBytes += int64(len(data))
		result.TotalNodes += nodes
		result.ErrorNodes += errorNodes

		stats := languages[file.grammar.id]
		if stats == nil {
			stats = &LanguageStats{ID: file.grammar.id, Name: file.grammar.name}
			languages[file.grammar.id] = stats
		}
		stats.Files++
		stats.Lines += lines
		stats.Bytes += int64(len(data))
		stats.Nodes += nodes
		stats.ErrorNodes += errorNodes

		result.Files = append(result.Files, FileStats{
			Path:       file.rel,
			Language:   file.grammar.name,
			Lines:      lines,
			Bytes:      int64(len(data)),
			Nodes:      nodes,
			ErrorNodes: errorNodes,
		})
		parsedFiles = append(parsedFiles, &parsedFile{
			path:         file.rel,
			languageID:   file.grammar.id,
			languageName: file.grammar.name,
			lines:        lines,
			bytes:        int64(len(data)),
			nodes:        nodes,
			errorNodes:   errorNodes,
			imports:      imports,
			javaPackage:  javaPackage,
			csNamespaces: csNamespaces,
			symbols:      symbols,
		})
		return nil
	}

	lastProgress := time.Now()
	if progress != nil && len(files) > 0 {
		progress(Progress{
			Phase:        "parsing",
			FilesTotal:   len(files),
			FilesSkipped: parseSkipped,
			CurrentFile:  files[0].rel,
		})
	}
	for i, file := range files {
		if err := parseOne(file); err != nil {
			return nil, parseSkipped, err
		}
		if progress != nil && (i == len(files)-1 || time.Since(lastProgress) >= 100*time.Millisecond) {
			progress(Progress{
				Phase:        "parsing",
				FilesTotal:   len(files),
				FilesDone:    i + 1,
				FilesParsed:  result.FilesParsed,
				FilesSkipped: parseSkipped,
				CurrentFile:  file.rel,
			})
			lastProgress = time.Now()
		}
	}

	for _, stats := range languages {
		result.Languages = append(result.Languages, *stats)
	}
	return parsedFiles, parseSkipped, nil
}

func parseSource(ctx context.Context, parser *sitter.Parser, src []byte) *sitter.Tree {
	length := len(src)
	options := &sitter.ParseOptions{
		ProgressCallback: func(sitter.ParseState) bool {
			return ctx.Err() != nil
		},
	}
	return parser.ParseWithOptions(func(offset int, _ sitter.Point) []byte {
		if offset < length {
			return src[offset:]
		}
		return nil
	}, nil, options)
}

func countNodes(node *sitter.Node) (total, errors int64) {
	total = 1
	if node.IsError() || node.IsMissing() {
		errors = 1
	}
	for i := range node.ChildCount() {
		childTotal, childErrors := countNodes(node.Child(i))
		total += childTotal
		errors += childErrors
	}
	return total, errors
}

func countLines(data []byte) int64 {
	if len(data) == 0 {
		return 0
	}
	lines := int64(bytes.Count(data, []byte{'\n'}))
	if data[len(data)-1] != '\n' {
		lines++
	}
	return lines
}

var templateSuffixes = []string{
	".tera.rs", ".tera", ".tmpl.rs", ".rs.tmpl", ".j2", ".jinja", ".jinja2", ".hbs", ".mustache",
}

// isTemplatePath catches template sources that happen to use a source extension,
// such as Tokei's `*.tera.rs` files. Parsing those as Rust produces false errors.
func isTemplatePath(path string) bool {
	lower := strings.ToLower(path)
	for _, suffix := range templateSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

// isTemplateContent catches template files without a recognizable suffix. It
// intentionally looks for template block tags, not bare `{{` (common in Rust
// format strings).
func isTemplateContent(data []byte) bool {
	return bytes.Contains(data, []byte("{%")) && bytes.Contains(data, []byte("%}"))
}

func isBinary(data []byte) bool {
	if len(data) > 8000 {
		data = data[:8000]
	}
	return bytes.IndexByte(data, 0) >= 0
}

func shouldSkipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "vendor", "dist", "build", "target", "third_party", "__pycache__":
		return true
	}
	return false
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
