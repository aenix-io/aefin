package store

import (
	"bytes"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// Change is one commit that changed a record's file.
type Change struct {
	Actor   string `json:"actor"`
	At      string `json:"at"`
	Summary string `json:"summary"`
	Hash    string `json:"hash"`
}

// historyDepth bounds how many commits RecordHistory walks back.
const historyDepth = 600

// RecordHistory lists the commits that changed the file at p, newest
// first, at most limit of them within the last historyDepth commits.
func (s *Store) RecordHistory(p string, limit int) ([]Change, error) {
	var out []Change
	var newer []byte
	var newerC *gitdb.Commit
	newerOK := false
	walked := 0
	err := s.db.History(func(c gitdb.Commit) (bool, error) {
		walked++
		data, ok, err := s.db.FileAt(c.Hash, p)
		if err != nil {
			return false, err
		}
		if newerC != nil && (ok != newerOK || !bytes.Equal(data, newer)) {
			out = append(out, change(*newerC))
		}
		cc := c
		newer, newerOK, newerC = data, ok, &cc
		return len(out) < limit && walked < historyDepth, nil
	})
	if err != nil {
		return nil, err
	}
	if newerC != nil && newerOK && len(out) < limit && walked < historyDepth {
		out = append(out, change(*newerC)) // the commit that created it
	}
	return out, nil
}

func change(c gitdb.Commit) Change {
	return Change{Actor: c.Actor, At: c.When.UTC().Format(time.RFC3339), Summary: c.Summary, Hash: c.Hash}
}
