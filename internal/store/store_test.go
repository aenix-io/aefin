package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aefin/pkg/fin"
)

// TestOpenRefusesDataItCannotRead: the books must never load with a part
// missing. A directory of the clone whose object is gone stops the start
// while no whole copy is at hand; with the data repository there the clone
// is repaired from it, everything is loaded and the repair is reported.
func TestOpenRefusesDataItCannotRead(t *testing.T) {
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	origin, dir := t.TempDir(), filepath.Join(t.TempDir(), "clone")
	git(origin, "init", "-q", "--bare", "-b", "main")
	open := func() (*Store, error) {
		return Open(context.Background(), Options{Dir: dir, Remote: gitstore.Remote{URL: origin},
			Git:  gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}},
			Init: []Write{{Path: EntityPath("e1"), Value: fin.Entity{ID: "e1"}}, {Path: RulePath("r1"), Value: fin.Rule{ID: "r1"}}}})
	}
	s, err := open()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{EntityPath("e1"), RulePath("r1")} {
		if _, ok := s.File(p); !ok {
			t.Fatalf("%s is not loaded", p)
		}
	}
	tree := git(dir, "rev-parse", s.Head()+":entities")
	// The first commit's objects are loose files.
	gitDir := git(dir, "rev-parse", "--absolute-git-dir")
	if err := os.Remove(filepath.Join(gitDir, "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(origin, origin+".away"); err != nil {
		t.Fatal(err)
	}
	if s, err := open(); err == nil {
		t.Fatalf("opened with %d of the files", len(s.files))
	}
	if err := os.Rename(origin+".away", origin); err != nil {
		t.Fatal(err)
	}
	again, err := open()
	if err != nil {
		t.Fatal(err)
	}
	if len(again.files) != len(s.files) || again.Head() != s.Head() || again.DB().Health().Recovery == nil {
		t.Fatalf("repaired to %d files of %d at %s, health %+v", len(again.files), len(s.files), again.Head(), again.DB().Health())
	}
}
