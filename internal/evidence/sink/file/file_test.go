package file

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/evidence"
	"github.com/zendern/priskinator/internal/evidence/sink"
)

func TestDirPut(t *testing.T) {
	dir := t.TempDir()
	r := evidence.Record{Key: "github.com/acme/.github/evaluations/1.json", Data: []byte("record")}
	var s sink.Sink = Dir(dir)
	// The second Put is a retry of a record that was already stored.
	for range 2 {
		if err := s.Put(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "github.com", "acme", ".github", "evaluations", "1.json"))
		if err != nil || string(got) != string(r.Data) {
			t.Errorf("stored %q, %v; want the record", got, err)
		}
	}
}

func TestDirPutNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	r := evidence.Record{Key: "a/b/evaluations/1.json", Data: []byte("first")}
	if err := Dir(dir).Put(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	r.Data = []byte("second")
	err := Dir(dir).Put(context.Background(), r)
	if !errors.Is(err, sink.ErrConflict) || !strings.Contains(err.Error(), r.Key) {
		t.Errorf("Put = %v, want ErrConflict naming the key", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, r.Key)); string(got) != "first" {
		t.Errorf("stored %q, want the first record kept", got)
	}
}

func TestDirPutErrors(t *testing.T) {
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()

	parent := t.TempDir()
	dir := filepath.Join(parent, "store")
	if err := os.MkdirAll(filepath.Join(dir, "dir", "1.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(parent, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		ctx context.Context
		dir string
		key string
	}{
		"canceled":            {canceled, dir, "a/1.json"},
		"no directory":        {ctx, filepath.Join(parent, "missing"), "a/1.json"},
		"parent is a file":    {ctx, dir, "file/1.json"},
		"key is a directory":  {ctx, dir, "dir/1.json"},
		"key is the root":     {ctx, dir, "."},
		"key too long":        {ctx, dir, "a/" + strings.Repeat("x", 300)},
		"key leaves the root": {ctx, dir, "../1.json"},
		"symlink leaves root": {ctx, dir, "link/1.json"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Dir(tt.dir).Put(tt.ctx, evidence.Record{Key: tt.key, Data: []byte("x")}); err == nil {
				t.Error("Put succeeded")
			}
		})
	}
	for _, p := range []string{"1.json", "missing"} {
		if _, err := os.Lstat(filepath.Join(parent, p)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Put touched %s outside the store: %v", p, err)
		}
	}
}

type brokenFile struct {
	io.WriteCloser
	writeErr, closeErr error
}

func (f brokenFile) Write(p []byte) (int, error) {
	n, _ := f.WriteCloser.Write(p[:1])
	return n, f.writeErr
}

func (f brokenFile) Close() error {
	_ = f.WriteCloser.Close()
	return f.closeErr
}

// TestDirPutRemovesPartialRecords checks that a failed write is reported and
// leaves nothing behind, so a retry can store the record.
func TestDirPutRemovesPartialRecords(t *testing.T) {
	full := errors.New("disk full")
	for name, broken := range map[string]brokenFile{"write": {writeErr: full}, "close": {closeErr: full}} {
		t.Run(name, func(t *testing.T) {
			open := create
			t.Cleanup(func() { create = open })
			create = func(root *os.Root, name string) (io.WriteCloser, error) {
				f, err := open(root, name)
				broken.WriteCloser = f
				return broken, err
			}
			dir := t.TempDir()
			r := evidence.Record{Key: "a/b/1.json", Data: []byte("record")}
			if err := Dir(dir).Put(context.Background(), r); !errors.Is(err, full) {
				t.Errorf("Put = %v, want %v", err, full)
			}
			create = open
			if err := Dir(dir).Put(context.Background(), r); err != nil {
				t.Errorf("retry = %v", err)
			}
		})
	}
}
