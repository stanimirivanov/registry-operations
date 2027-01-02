package promotion

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
)

// Authority is a complete, unambiguous recorded observation. Package order
// is candidate releases, candidate Argo, retained releases, retained Argo.
// Sources are independently resolved addresses in D P W E order.
type Authority struct {
	IDs     [4]uint64
	Private [4]bool
	Sources [4]string
	Grants  string
}

// Authority returns the comparison target, never evidence of current access.
func (r Request) Authority() Authority {
	e := r.expected.Enrollment
	var a Authority
	for i, p := range []repository{e.CandidateReleases, e.CandidateArgo, e.RetainedReleases, e.RetainedArgo} {
		a.IDs[i] = p.ID
		a.Private[i] = p.Visibility == "private"
	}
	for i, m := range r.expected.mappings() {
		a.Sources[i] = m.Source
	}
	a.Grants = "candidate-read/retained-write/independent-readback"
	return a
}

// Offline borrows a private disposable directory, recorded inputs and a
// separate custody key. Completion is previously authenticated evidence for
// replay, not an instruction to sign. Inspect must fail on ambiguous records.
type Offline struct {
	Replay           Replay
	Verifier         Cosign
	Store            *os.Root
	Inspect          func() (Authority, error)
	Key              ed25519.PublicKey
	Completion       SignedRecord
	completionDigest string // exact envelope when replaying a public test key
}

// Resume verifies all candidate roles, appends missing records exclusively
// and verifies the retained bytes again. On interruption reopen the same
// private store with unchanged authority. No registry operations are available.
func (r Request) Resume(ctx context.Context, s Offline) (Result, error) {
	return r.resume(ctx, s, s.Verifier.authenticate, nil)
}

type boundary func(role string, after bool) error

func (r Request) resume(ctx context.Context, s Offline, verify authenticator, hook boundary) (Result, error) {
	var zero Result
	if s.Store == nil || s.Inspect == nil || len(s.Key) != ed25519.PublicKeySize || r.id == "" {
		return zero, refused
	}
	lock, err := s.Store.Open(".")
	if err != nil {
		return zero, refused
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return zero, refused
	}
	current := func() bool {
		a, err := s.Inspect()
		return err == nil && a == r.Authority() && ctx.Err() == nil
	}
	if !current() || r.verify(ctx, s.Replay, verify) != nil {
		return zero, refused
	}
	mappings := r.expected.mappings()
	window, err := json.Marshal([]any{hash(s.Key), s.Verifier.RootDigest, s.Replay.Earliest, s.Replay.Latest})
	if err != nil {
		return zero, refused
	}
	policy := hash(window)
	var names [4]string
	var data [4][]byte
	for i, m := range mappings {
		names[i] = r.expected.Selection.Descriptor + "-" + m.Role
		data[i], err = json.Marshal(struct {
			Request string
			Policy  string
			Mapping Mapping
			Object  Object
		}{r.id, policy, m, s.Replay.Objects[i]})
		if err != nil {
			return zero, refused
		}
	}
	receipt := r.id + "-completion"
	resolve := func(record SignedRecord) (Result, error) {
		if s.completionDigest != "" {
			encoded, err := json.Marshal(record)
			if err != nil || hash(encoded) != s.completionDigest {
				return zero, refused
			}
		}
		result, err := r.Resolve(s.Key, func(string) ([]SignedRecord, error) { return []SignedRecord{record}, nil })
		if err != nil || result.Readback().Evidence != r.expected.Selection.Inventory {
			return zero, refused
		}
		return result, nil
	}
	// Preflight even the last destination before attempting the first append.
	raw, complete, err := readRecord(s.Store, receipt, 100<<10)
	if err != nil {
		return zero, refused
	}
	record := s.Completion
	if complete {
		record = SignedRecord{}
		if json.Unmarshal(raw, &record) != nil {
			return zero, refused
		}
		encoded, _ := json.Marshal(record)
		if !bytes.Equal(encoded, raw) {
			return zero, refused
		}
	}
	if _, err := resolve(record); err != nil {
		return zero, refused
	}
	var pending []int
	for _, i := range []int{2, 3, 0, 1} {
		b, found, err := readRecord(s.Store, names[i], len(data[i]))
		if err != nil || found && !bytes.Equal(b, data[i]) || !found && complete {
			return zero, refused
		}
		if !found {
			pending = append(pending, i)
		}
	}
	appendOne := func(role, name string, b []byte) bool {
		if !current() || hook != nil && hook(role, false) != nil {
			return false
		}
		if publish(s.Store, lock, name, b) != nil {
			return false
		}
		return hook == nil || hook(role, true) == nil
	}
	for _, i := range pending {
		if !appendOne(mappings[i].Role, names[i], data[i]) {
			return zero, refused
		}
	}
	retained := s.Replay
	for i, name := range names {
		b, ok, err := readRecord(s.Store, name, len(data[i]))
		var value struct{ Object Object }
		if err != nil || !ok || !bytes.Equal(b, data[i]) || json.Unmarshal(b, &value) != nil {
			return zero, refused
		}
		retained.Objects[i] = value.Object
	}
	if !current() || r.verify(ctx, retained, verify) != nil {
		return zero, refused
	}
	if !complete {
		raw, err = json.Marshal(record)
		if err != nil || !appendOne("completion", receipt, raw) {
			return zero, refused
		}
	}
	got, ok, err := readRecord(s.Store, receipt, 100<<10)
	if err != nil || !ok || !bytes.Equal(got, raw) || !current() {
		return zero, refused
	}
	return resolve(record)
}

func readRecord(root *os.Root, name string, max int) ([]byte, bool, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, refused
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return nil, false, refused
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return nil, false, refused
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil || len(b) > max {
		return nil, false, refused
	}
	return b, true, nil
}

// A crash can strand a private temporary file, never a partial final name.
func publish(root *os.Root, dir *os.File, name string, b []byte) error {
	tmp := ".pending-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return refused
	}
	defer root.Remove(tmp)
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || root.Link(tmp, name) != nil || dir.Sync() != nil {
		return refused
	}
	return nil
}
