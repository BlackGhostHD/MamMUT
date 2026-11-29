package history

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const (
	cutoffDate     = "2025-03-01"
	maxHotspots    = 100
	maxCoChanges   = 200
	maxRecent      = 12
	maxCommitFiles = 40
	// Co-change ignores the newest commits shown in Recent commits. In-flight
	// work often touches spec/implementation pairs together and would otherwise
	// dominate the coupling signal.
	coChangeRecentExclusion = maxRecent
)

// HistoryReport summarizes commit history and change coupling.
type HistoryReport struct {
	Available        bool            `json:"available"`
	Error            string          `json:"error,omitempty"`
	Cutoff           string          `json:"cutoff"`
	TotalCommits     int             `json:"total_commits"`
	FirstCommit      string          `json:"first_commit,omitempty"`
	LastCommit       string          `json:"last_commit,omitempty"`
	ChangedFiles     int             `json:"changed_files"`
	Before           Period          `json:"before"`
	After            Period          `json:"after"`
	Hotspots         []Hotspot       `json:"hotspots" nullable:"false"`
	CoChanges        []CoChange      `json:"co_changes" nullable:"false"`
	CoChangeExcluded int             `json:"co_change_excluded" doc:"Newest commits excluded from co-change pairs"`
	RecentCommits    []CommitInfo    `json:"recent_commits" nullable:"false"`
	Activity         []MonthActivity `json:"activity" nullable:"false"`
	HotspotsCapped   bool            `json:"hotspots_capped"`
}

// MonthActivity is one month of commit counts.
type MonthActivity struct {
	Month   string `json:"month"`
	Commits int    `json:"commits"`
}

// Period is a before/after bucket around the cutoff date.
type Period struct {
	Label        string `json:"label"`
	Commits      int    `json:"commits"`
	FilesChanged int    `json:"files_changed"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
}

// Hotspot is a frequently changed current source file.
type Hotspot struct {
	Path        string `json:"path"`
	Commits     int    `json:"commits"`
	Additions   int    `json:"additions"`
	Deletions   int    `json:"deletions"`
	Churn       int    `json:"churn" doc:"Commit-touch churn proxy"`
	Before      int    `json:"before"`
	After       int    `json:"after"`
	LastChanged string `json:"last_changed,omitempty"`
}

// CoChange counts commits that touched both files.
type CoChange struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Count  int    `json:"count"`
}

// CommitInfo is a recent commit shown in the history panel.
type CommitInfo struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

type fileStats struct {
	commits     int
	before      int
	after       int
	lastChanged string
}

type periodTracker struct {
	commits      int
	filesChanged map[string]struct{}
}

// Analyze reads the default branch history and measures touch churn and
// co-change coupling for the currently parsed files. It deliberately avoids
// diff stats, which would force blob fetches on a filtered clone.
func Analyze(ctx context.Context, root string, currentFiles []string) HistoryReport {
	report := HistoryReport{
		Available:     true,
		Cutoff:        cutoffDate,
		Hotspots:      []Hotspot{},
		CoChanges:     []CoChange{},
		RecentCommits: []CommitInfo{},
		Activity:      []MonthActivity{},
		Before:        Period{Label: "before " + cutoffDate},
		After:         Period{Label: "after " + cutoffDate},
	}
	known := make(map[string]struct{}, len(currentFiles))
	for _, path := range currentFiles {
		known[path] = struct{}{}
	}
	if len(known) == 0 {
		report.Error = "no parsed files to inspect"
		return report
	}

	cmd := exec.CommandContext(ctx, "git",
		"-C", root,
		"-c", "core.quotePath=false",
		"log", "--no-merges", "--date=short",
		"--pretty=format:@@%H%x09%ad%x09%s",
		"--name-only", "--no-renames",
	)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		report.Available = false
		report.Error = err.Error()
		return report
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		report.Available = false
		report.Error = err.Error()
		return report
	}

	files := make(map[string]*fileStats)
	pairs := make(map[[2]string]int)
	activity := make(map[string]int)
	before := periodTracker{filesChanged: make(map[string]struct{})}
	after := periodTracker{filesChanged: make(map[string]struct{})}
	cutoff, _ := time.Parse("2006-01-02", cutoffDate)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	currentCommit := false
	commitFiles := make(map[string]struct{}, 8)
	commitDate := ""

	flushCommit := func() {
		if !currentCommit {
			return
		}
		report.TotalCommits++
		if len(commitDate) >= 7 {
			activity[commitDate[:7]]++
		}
		parsedDate, err := time.Parse("2006-01-02", commitDate)
		isBefore := err == nil && parsedDate.Before(cutoff)
		if isBefore {
			before.commits++
		} else {
			after.commits++
		}

		for path := range commitFiles {
			stats := files[path]
			if stats == nil {
				stats = &fileStats{}
				files[path] = stats
			}
			stats.commits++
			if isBefore {
				stats.before++
				before.filesChanged[path] = struct{}{}
			} else {
				stats.after++
				after.filesChanged[path] = struct{}{}
			}
			if commitDate > stats.lastChanged {
				stats.lastChanged = commitDate
			}
		}

		if len(commitFiles) >= 2 && len(commitFiles) <= maxCommitFiles && report.TotalCommits > coChangeRecentExclusion {
			paths := make([]string, 0, len(commitFiles))
			for path := range commitFiles {
				paths = append(paths, path)
			}
			sort.Strings(paths)
			for i := 0; i < len(paths); i++ {
				for j := i + 1; j < len(paths); j++ {
					pairs[[2]string{paths[i], paths[j]}]++
				}
			}
		}
		currentCommit = false
		commitFiles = make(map[string]struct{}, 8)
	}

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "@@") {
			flushCommit()
			currentCommit = true
			parts := strings.SplitN(strings.TrimPrefix(line, "@@"), "\t", 3)
			if len(parts) == 3 {
				commitDate = parts[1]
				if len(report.RecentCommits) < maxRecent {
					hash := parts[0]
					if len(hash) > 10 {
						hash = hash[:10]
					}
					report.RecentCommits = append(report.RecentCommits, CommitInfo{
						Hash:    hash,
						Date:    parts[1],
						Subject: parts[2],
					})
				}
				if report.LastCommit == "" {
					report.LastCommit = parts[1]
				}
				report.FirstCommit = parts[1]
			}
			continue
		}
		if !currentCommit || line == "" {
			continue
		}
		path := strings.TrimPrefix(strings.TrimSpace(line), "./")
		if _, ok := known[path]; !ok {
			continue
		}
		commitFiles[path] = struct{}{}
	}
	flushCommit()
	if err := scanner.Err(); err != nil {
		report.Available = false
		report.Error = err.Error()
		_ = cmd.Wait()
		return report
	}
	if err := cmd.Wait(); err != nil {
		report.Available = false
		report.Error = strings.TrimSpace(stderr.String())
		if report.Error == "" {
			report.Error = err.Error()
		}
		return report
	}

	report.Before.FilesChanged = len(before.filesChanged)
	report.Before.Commits = before.commits
	report.After.FilesChanged = len(after.filesChanged)
	report.After.Commits = after.commits
	report.ChangedFiles = len(files)
	report.CoChangeExcluded = min(report.TotalCommits, coChangeRecentExclusion)
	if len(report.FirstCommit) >= 7 && len(report.LastCommit) >= 7 {
		first, errFirst := time.Parse("2006-01", report.FirstCommit[:7])
		last, errLast := time.Parse("2006-01", report.LastCommit[:7])
		if errFirst == nil && errLast == nil {
			for month := first; !month.After(last); month = month.AddDate(0, 1, 0) {
				key := month.Format("2006-01")
				report.Activity = append(report.Activity, MonthActivity{
					Month:   key,
					Commits: activity[key],
				})
			}
		}
	}

	for path, stats := range files {
		report.Hotspots = append(report.Hotspots, Hotspot{
			Path:        path,
			Commits:     stats.commits,
			Churn:       stats.commits,
			Before:      stats.before,
			After:       stats.after,
			LastChanged: stats.lastChanged,
		})
	}
	sort.Slice(report.Hotspots, func(i, j int) bool {
		if report.Hotspots[i].Commits == report.Hotspots[j].Commits {
			return report.Hotspots[i].Path < report.Hotspots[j].Path
		}
		return report.Hotspots[i].Commits > report.Hotspots[j].Commits
	})
	if len(report.Hotspots) > maxHotspots {
		report.Hotspots = report.Hotspots[:maxHotspots]
		report.HotspotsCapped = true
	}

	for pair, count := range pairs {
		report.CoChanges = append(report.CoChanges, CoChange{
			Source: pair[0],
			Target: pair[1],
			Count:  count,
		})
	}
	sort.Slice(report.CoChanges, func(i, j int) bool {
		if report.CoChanges[i].Count == report.CoChanges[j].Count {
			if report.CoChanges[i].Source == report.CoChanges[j].Source {
				return report.CoChanges[i].Target < report.CoChanges[j].Target
			}
			return report.CoChanges[i].Source < report.CoChanges[j].Source
		}
		return report.CoChanges[i].Count > report.CoChanges[j].Count
	})
	if len(report.CoChanges) > maxCoChanges {
		report.CoChanges = report.CoChanges[:maxCoChanges]
	}

	return report
}
