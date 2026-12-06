package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, s := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func storeFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(filepath.Join(dir, ".beads"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// ADR-0067: a store migrates to one file per bead, an export keeps that
// layout without being told, and two PRs closing neighbouring steps of one
// plan merge with no conflict.
func TestPlanNormalizePerBead(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	rift := `{"id":"acme-rift-1","status":"open","title":"cut"}` + "\n" +
		`{"id":"acme-rift-2","status":"open","title":"seal"}` + "\n" +
		`{"id":"acme-rift-10","status":"open","title":"ship"}` + "\n"
	writeFiles(t, dir, map[string]string{
		".beads/plans/acme-rift.jsonl": rift,
		".beads/plans/acme-dock.jsonl": `{"id":"acme-dock-1","status":"open","title":"dock"}` + "\n",
	})
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "store")

	// Migrate.
	out := normalize(t, "-C", dir, "-split", "-per-bead", "-write")
	if !strings.Contains(out, "remove  .beads/plans/acme-rift.jsonl (its steps moved into per-bead files)") {
		t.Errorf("migration output:\n%s", out)
	}
	want := []string{
		".beads/plans/acme-dock/acme-dock-1.jsonl",
		".beads/plans/acme-rift/acme-rift-1.jsonl",
		".beads/plans/acme-rift/acme-rift-10.jsonl",
		".beads/plans/acme-rift/acme-rift-2.jsonl",
	}
	if got := storeFiles(t, dir); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("files after migration = %v", got)
	}
	if got := readFile(t, filepath.Join(dir, want[1])); got != `{"id":"acme-rift-1","status":"open","title":"cut"}`+"\n" {
		t.Errorf("bead file = %q", got)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "per bead")

	// An export as the scripts run it: shards deleted, bd's monolith staged,
	// -split without -per-bead. The layout is kept and one file changes.
	base := filepath.Join(t.TempDir(), "base.jsonl")
	export := func(closed string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(dir, ".beads/plans")); err != nil {
			t.Fatal(err)
		}
		db := strings.ReplaceAll(rift, `"`+closed+`","status":"open"`, `"`+closed+`","status":"closed"`) +
			`{"id":"acme-dock-1","status":"open","title":"dock"}` + "\n"
		writeFiles(t, dir, map[string]string{".beads/store.jsonl": db})
		normalize(t, "-C", dir, "-split", "-merge", "HEAD", "-merge-base", base, "-plans", "all", "-write")
	}
	gitIn(t, dir, "checkout", "-q", "-b", "one")
	export("acme-rift-1")
	if got := storeFiles(t, dir); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("files after export = %v", got)
	}
	st, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if err != nil || strings.TrimSpace(string(st)) != "M .beads/plans/acme-rift/acme-rift-1.jsonl" {
		t.Fatalf("export changed more than its bead: %q %v", st, err)
	}
	gitIn(t, dir, "commit", "-qam", "close 1")

	gitIn(t, dir, "checkout", "-q", "-b", "two", "main")
	os.Remove(base)
	export("acme-rift-2")
	gitIn(t, dir, "commit", "-qam", "close 2")

	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "m1", "one")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "m2", "two") // fails the test on a conflict
	for _, id := range []string{"acme-rift-1", "acme-rift-2"} {
		if got := readFile(t, filepath.Join(dir, ".beads/plans/acme-rift/"+id+".jsonl")); !strings.Contains(got, `"closed"`) {
			t.Errorf("%s after both merges: %q", id, got)
		}
	}
}
