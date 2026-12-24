package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A damaged object in the history, which no screen reads, is said by the
// probes and named by the status; the server stays in service.
func TestADamagedRepositoryIsNotHidden(t *testing.T) {
	w := newFinWorld(t)
	state := func() (ready, health any, status map[string]any) {
		t.Helper()
		if err := w.st.DB().CheckHistory(t.Context()); err != nil {
			t.Fatal(err)
		}
		status, _ = w.json(t, "GET", "/api/status", nil, http.StatusOK)["repository"].(map[string]any)
		return w.json(t, "GET", "/readyz", nil, http.StatusOK)["repository"], w.json(t, "GET", "/healthz", nil, http.StatusOK)["repository"], status
	}
	if ready, health, st := state(); ready != nil || health != nil || st["state"] != "ok" || st["checked_at"] == "" {
		t.Fatalf("whole: %v %v %v", ready, health, st)
	}
	dir := w.st.DB().Repo().Dir()
	out, err := exec.Command("git", "--git-dir="+dir, "rev-parse", "HEAD~1^{tree}").Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(string(out))
	if err := os.Remove(filepath.Join(dir, "objects", hash[:2], hash[2:])); err != nil {
		t.Fatal(err)
	}
	ready, health, st := state()
	problems, _ := st["problems"].([]any)
	if ready != "damaged" || health != "damaged" || st["state"] != "damaged" || len(problems) != 1 || !strings.Contains(problems[0].(string), hash) {
		t.Fatalf("damaged: %v %v %v", ready, health, st)
	}
}
