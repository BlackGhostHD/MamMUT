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
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"backend/internal/history"
	"backend/internal/semgrep"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

const (
	maxCloneDuration      = 5 * time.Minute
	maxFileDetails        = 200
	maxSourceFileBytes    = 16 << 20
	maxCandidateFiles     = 20000
	maxCandidateFileBytes = 512 << 20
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
	ParseErrorFiles   []ParseErrorFile      `json:"parse_error_files" nullable:"false" doc:"Top files with parser ERROR/MISSING nodes, independent of the file-list cap"`
	Languages         []LanguageStats       `json:"languages" nullable:"false" doc:"Per-language totals, sorted by lines"`
	Files             []FileStats           `json:"files" nullable:"false" doc:"Largest parsed files by node count"`
	FilePaths         []string              `json:"file_paths" nullable:"false" doc:"All parsed source paths, independent of the display cap"`
	FileListTruncated bool                  `json:"file_list_truncated" doc:"Whether the per-file list was capped at 200 rows"`
	Lint              semgrep.Report        `json:"lint" nullable:"false" doc:"Semgrep code-smell findings"`
	History           history.HistoryReport `json:"history" nullable:"false" doc:"Commit history, hotspots, and co-change coupling"`
	Graph             Graph                 `json:"graph" nullable:"false" doc:"File-level import graph with Louvain communities and coupling metrics"`
	DurationMS        int64                 `json:"duration_ms" doc:"Time spent cloning and parsing, in milliseconds"`
}

// ParseErrorFile is one source file with parser ERROR/MISSING nodes.
type ParseErrorFile struct {
	Path       string `json:"path"`
	Language   string `json:"language"`
	ErrorNodes int64  `json:"error_nodes"`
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

	target, err := validateRepoURL(ctx, repoURL)
	if err != nil {
		return nil, &InvalidURLError{Reason: err.Error()}
	}

	report(Progress{Phase: "cloning"})
	dir, err := os.MkdirTemp("", "mammut-repo-")
	if err != nil {
		return nil, fmt.Errorf("create temporary directory: %w", err)
	}
	defer os.RemoveAll(dir)

	if err := cloneRepository(ctx, target, dir); err != nil {
		return nil, err
	}

	commit, err := gitOutput(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, &RepositoryError{Reason: "could not read repository HEAD: " + err.Error()}
	}

	result := &Result{
		RepoURL:         repoURL,
		Commit:          commit,
		Languages:       []LanguageStats{},
		Files:           []FileStats{},
		FilePaths:       []string{},
		ParseErrorFiles: []ParseErrorFile{},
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
		FilesTotal:   len(paths),
		FilesParsed:  result.FilesParsed,
		FilesSkipped: parseSkipped,
		CurrentFile:  "preparing Semgrep scan",
	})
	lintDone := make(chan struct{})
	lintStopped := make(chan struct{})
	go func() {
		defer close(lintStopped)
		started := time.Now()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-lintDone:
				return
			case <-ticker.C:
				report(Progress{
					Phase:        "linting",
					FilesTotal:   len(paths),
					FilesParsed:  result.FilesParsed,
					FilesSkipped: parseSkipped,
					CurrentFile:  fmt.Sprintf("Semgrep scanning %d parsed files (%s)", len(paths), time.Since(started).Round(time.Second)),
				})
			}
		}
	}()
	result.Lint = semgrep.Run(ctx, dir, paths, func(lint semgrep.Progress) {
		report(Progress{
			Phase:        "linting",
			FilesTotal:   lint.Total,
			FilesDone:    lint.Done,
			FilesParsed:  result.FilesParsed,
			FilesSkipped: parseSkipped,
			CurrentFile:  lint.Current,
		})
	})
	close(lintDone)
	<-lintStopped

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

type repoTarget struct {
	URL     *url.URL
	Host    string
	Port    string
	Address net.IP
}

func validateRepoURL(ctx context.Context, raw string) (*repoTarget, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("repository URL is not a valid URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("repository URL must use http or https")
	}
	if u.User != nil {
		return nil, errors.New("repository URL must not contain credentials")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("repository URL is missing a host")
	}
	if strings.Trim(u.Path, "/") == "" {
		return nil, errors.New("repository URL is missing a repository path")
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve repository host %q: %w", host, err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("repository host %q has no addresses", host)
	}
	var chosen net.IP
	for _, addr := range ips {
		if !isPublicAddress(addr.IP) {
			return nil, fmt.Errorf("repository host %q resolves to a non-public address", host)
		}
		if chosen == nil || (chosen.To4() == nil && addr.IP.To4() != nil) {
			chosen = addr.IP
		}
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return &repoTarget{URL: u, Host: host, Port: port, Address: chosen}, nil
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

func gitEnvironment() []string {
	keys := []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "XDG_CONFIG_HOME"}
	env := make([]string, 0, len(keys)+5)
	for _, key := range keys {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_LFS_SKIP_SMUDGE=1",
		"GIT_ALLOW_PROTOCOL=http:https",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	)
}

func cloneRepository(ctx context.Context, target *repoTarget, dir string) error {
	cloneCtx, cancel := context.WithTimeout(ctx, maxCloneDuration)
	defer cancel()

	address := target.Address.String()
	if target.Address.To4() == nil {
		address = "[" + address + "]"
	}
	resolveRule := fmt.Sprintf("%s:%s:%s", target.Host, target.Port, address)
	cmd := exec.CommandContext(cloneCtx, "git",
		"-c", "http.followRedirects=false",
		"-c", "http.curloptResolve="+resolveRule,
		"clone",
		"--filter=blob:none", "--shallow-since=2024-01-01", "--single-branch", "--no-tags", "--quiet", "--", target.URL.String(), dir)
	cmd.Env = gitEnvironment()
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
		return &RepositoryError{Reason: "could not clone repository"}
	}
	return nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmdArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	cmd.Env = gitEnvironment()
	out, err := cmd.Output()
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
	var candidateBytes int64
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
		if len(files) >= maxCandidateFiles || candidateBytes >= maxCandidateFileBytes {
			result.FilesSkipped++
			return fs.SkipAll
		}

		if isTemplatePath(path) {
			result.FilesSkipped++
			return nil
		}

		g, ok := grammarForPath(path)
		if !ok {
			result.FilesSkipped++
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() > maxSourceFileBytes {
			result.FilesSkipped++
			return nil
		}
		candidateBytes += info.Size()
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

type parseOutcome struct {
	file    *parsedFile
	stats   LanguageStats
	lines   int64
	bytes   int64
	nodes   int64
	errors  int64
	parsed  bool
	skipped bool
	err     error
}

// parseFile parses one file with a worker-local parser. It never touches the
// shared Result, so workers can run in parallel without locks.
func parseFile(ctx context.Context, parser *sitter.Parser, currentGrammar *string, file sourceFile) parseOutcome {
	info, statErr := os.Stat(file.path)
	if statErr != nil || info.Size() > maxSourceFileBytes {
		return parseOutcome{skipped: true}
	}
	data, err := os.ReadFile(file.path)
	if err != nil || isBinary(data) || isTemplateContent(data) {
		return parseOutcome{skipped: true}
	}
	if *currentGrammar != file.grammar.id {
		if err := parser.SetLanguage(file.grammar.sitter); err != nil {
			return parseOutcome{skipped: true}
		}
		*currentGrammar = file.grammar.id
	}

	tree := parseSource(ctx, parser, data)
	if tree == nil {
		if ctx.Err() != nil {
			return parseOutcome{err: ctx.Err()}
		}
		return parseOutcome{skipped: true}
	}
	nodes, errorNodes := countNodes(tree.RootNode())
	if errorNodes > 0 && isFixturePath(file.rel) {
		tree.Close()
		return parseOutcome{skipped: true}
	}
	if errorNodes > 0 && (isTestPath(file.rel) || isGeneratedPath(file.rel)) {
		// Tests and generated/binding sources are allowed to use odd syntax.
		// Keep the file in the graph, but do not let parser noise from these
		// non-authored sources dominate the production parse-health score.
		errorNodes = 0
	}
	imports := extractImports(file.grammar.id, tree.RootNode(), data)
	javaPackage, csNamespaces := declaredMetadata(file.grammar.id, tree.RootNode(), data)
	symbols := extractSymbols(tree.RootNode(), data)
	tree.Close()

	lines := countLines(data)
	languageName := file.grammar.name
	return parseOutcome{
		parsed: true,
		lines:  lines,
		bytes:  int64(len(data)),
		nodes:  nodes,
		errors: errorNodes,
		stats: LanguageStats{
			ID:         file.grammar.id,
			Name:       languageName,
			Files:      1,
			Lines:      lines,
			Bytes:      int64(len(data)),
			Nodes:      nodes,
			ErrorNodes: errorNodes,
		},
		file: &parsedFile{
			path:         file.rel,
			languageID:   file.grammar.id,
			languageName: languageName,
			lines:        lines,
			bytes:        int64(len(data)),
			nodes:        nodes,
			errorNodes:   errorNodes,
			imports:      imports,
			javaPackage:  javaPackage,
			csNamespaces: csNamespaces,
			symbols:      symbols,
		},
	}
}

func parseSourceFiles(ctx context.Context, result *Result, files []sourceFile, progress ProgressFunc) ([]*parsedFile, int, error) {
	if len(files) == 0 {
		return nil, 0, nil
	}

	workerCount := runtime.GOMAXPROCS(0)
	if workerCount > 8 {
		workerCount = 8
	}
	if workerCount > len(files) {
		workerCount = len(files)
	}
	if workerCount < 1 {
		workerCount = 1
	}

	outcomes := make([]parseOutcome, len(files))
	jobs := make(chan int)
	events := make(chan int, workerCount*2)
	var workers sync.WaitGroup

	for worker := 0; worker < workerCount; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			parser := sitter.NewParser()
			defer parser.Close()
			currentGrammar := ""
			for index := range jobs {
				if ctx.Err() != nil {
					outcomes[index] = parseOutcome{err: ctx.Err()}
					events <- index
					continue
				}
				outcomes[index] = parseFile(ctx, parser, &currentGrammar, files[index])
				events <- index
			}
		}()
	}

	go func() {
		for index := range files {
			jobs <- index
		}
		close(jobs)
	}()
	go func() {
		workers.Wait()
		close(events)
	}()

	lastProgress := time.Now()
	if progress != nil {
		progress(Progress{
			Phase:        "parsing",
			FilesTotal:   len(files),
			FilesSkipped: 0,
			CurrentFile:  files[0].rel,
		})
	}

	done := 0
	parsedCount := 0
	skippedCount := 0
	for index := range events {
		done++
		outcome := outcomes[index]
		if outcome.parsed {
			parsedCount++
		}
		if outcome.skipped {
			skippedCount++
		}
		if progress != nil && (done == len(files) || time.Since(lastProgress) >= 100*time.Millisecond) {
			progress(Progress{
				Phase:        "parsing",
				FilesTotal:   len(files),
				FilesDone:    done,
				FilesParsed:  parsedCount,
				FilesSkipped: skippedCount,
				CurrentFile:  files[index].rel,
			})
			lastProgress = time.Now()
		}
	}

	for _, outcome := range outcomes {
		if outcome.err != nil {
			return nil, skippedCount, outcome.err
		}
	}

	languages := make(map[string]*LanguageStats)
	parsedFiles := make([]*parsedFile, 0, parsedCount)
	parseErrorFiles := make([]ParseErrorFile, 0)
	for _, outcome := range outcomes {
		if !outcome.parsed {
			continue
		}
		result.FilesParsed++
		result.TotalLines += outcome.lines
		result.TotalBytes += outcome.bytes
		result.TotalNodes += outcome.nodes
		result.ErrorNodes += outcome.errors
		if outcome.errors > 0 {
			parseErrorFiles = append(parseErrorFiles, ParseErrorFile{
				Path:       outcome.file.path,
				Language:   outcome.file.languageName,
				ErrorNodes: outcome.errors,
			})
		}

		stats := languages[outcome.stats.ID]
		if stats == nil {
			stats = &LanguageStats{ID: outcome.stats.ID, Name: outcome.stats.Name}
			languages[outcome.stats.ID] = stats
		}
		stats.Files += outcome.stats.Files
		stats.Lines += outcome.stats.Lines
		stats.Bytes += outcome.stats.Bytes
		stats.Nodes += outcome.stats.Nodes
		stats.ErrorNodes += outcome.stats.ErrorNodes

		result.FilePaths = append(result.FilePaths, outcome.file.path)
		result.Files = append(result.Files, FileStats{
			Path:       outcome.file.path,
			Language:   outcome.file.languageName,
			Lines:      outcome.lines,
			Bytes:      outcome.bytes,
			Nodes:      outcome.nodes,
			ErrorNodes: outcome.errors,
		})
		parsedFiles = append(parsedFiles, outcome.file)
	}

	result.FilesSkipped += skippedCount
	sort.Slice(parseErrorFiles, func(i, j int) bool {
		if parseErrorFiles[i].ErrorNodes == parseErrorFiles[j].ErrorNodes {
			return parseErrorFiles[i].Path < parseErrorFiles[j].Path
		}
		return parseErrorFiles[i].ErrorNodes > parseErrorFiles[j].ErrorNodes
	})
	if len(parseErrorFiles) > 20 {
		parseErrorFiles = parseErrorFiles[:20]
	}
	result.ParseErrorFiles = parseErrorFiles
	for _, stats := range languages {
		result.Languages = append(result.Languages, *stats)
	}
	return parsedFiles, skippedCount, nil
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

func isGeneratedPath(path string) bool {
	lower := strings.ToLower(filepath.ToSlash(path))
	base := lower[strings.LastIndex(lower, "/")+1:]
	if (strings.HasPrefix(lower, "generated/") || strings.Contains(lower, "/generated/")) ||
		strings.Contains(lower, ".generated.") ||
		strings.HasSuffix(base, ".pb.go") ||
		strings.HasSuffix(base, ".g.cs") ||
		strings.HasSuffix(base, ".designer.cs") ||
		strings.HasSuffix(base, ".min.js") ||
		strings.HasSuffix(base, ".min.css") {
		return true
	}
	if strings.Contains(lower, "/tree_sitter/") {
		return true
	}
	if (strings.HasPrefix(lower, "bindings/") || strings.Contains(lower, "/bindings/")) &&
		(strings.HasSuffix(base, ".h") || strings.HasSuffix(base, ".c") ||
			strings.HasSuffix(base, ".cc") || strings.HasSuffix(base, ".m") ||
			strings.HasSuffix(base, ".mm")) {
		return true
	}
	switch base {
	case "parser.c", "parser.h", "binding.c", "binding.cc":
		return strings.HasPrefix(lower, "src/")
	}
	return false
}

func isTestPath(path string) bool {
	lower := strings.ToLower(filepath.ToSlash(path))
	parts := strings.Split(lower, "/")
	for _, part := range parts {
		if part == "test" || part == "tests" || part == "spec" || part == "__tests__" {
			return true
		}
	}
	base := parts[len(parts)-1]
	return strings.HasSuffix(base, "_test.go") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.")
}

// Fixture files often contain intentionally invalid code used to exercise a
// parser. They are skipped only when they actually produce parse errors.
func isFixturePath(path string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(path)), "/")
	for index, part := range parts {
		if part == "testdata" || part == "fixtures" {
			return true
		}
		if (part == "test" || part == "tests") &&
			index+1 < len(parts) &&
			(parts[index+1] == "data" || parts[index+1] == "fixtures") {
			return true
		}
	}
	return false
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
