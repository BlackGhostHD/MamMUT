package history

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func TestCoChangeExcludesNewestCommits(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "--quiet")
	runGit(t, root, "config", "user.name", "MamMUT Test")
	runGit(t, root, "config", "user.email", "mammut@example.com")
	for i := range 15 {
		for _, name := range []string{"a.txt", "b.txt"} {
			path := filepath.Join(root, name)
			if err := os.WriteFile(path, []byte{byte(i)}, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		runGit(t, root, "add", "a.txt", "b.txt")
		runGit(t, root, "commit", "--quiet", "-m", "commit")
	}

	report := Analyze(context.Background(), root, []string{"a.txt", "b.txt"})
	if !report.Available {
		t.Fatalf("history unavailable: %s", report.Error)
	}
	if report.TotalCommits != 15 {
		t.Fatalf("total commits = %d, want 15", report.TotalCommits)
	}
	if report.CoChangeExcluded != coChangeRecentExclusion {
		t.Fatalf("co-change excluded = %d, want %d", report.CoChangeExcluded, coChangeRecentExclusion)
	}
	if len(report.CoChanges) != 1 {
		t.Fatalf("co-change pairs = %#v, want one pair", report.CoChanges)
	}
	if got := report.CoChanges[0]; got.Source != "a.txt" || got.Target != "b.txt" || got.Count != 3 {
		t.Fatalf("co-change pair = %#v, want a.txt/b.txt x3", got)
	}
}
