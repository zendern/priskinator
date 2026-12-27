// Package file stores evidence records as files in a local directory.
package file

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/zendern/priskinator/internal/evidence"
	"github.com/zendern/priskinator/internal/evidence/sink"
)

// Dir is a sink.Sink that writes each record to a file under a directory, for
// local use and tests. It is not tamper-evident: anyone who can write to the
// directory can change it. The directory must exist.
type Dir string

// create opens a new file for writing. Tests replace it to reach the
// failed-write path.
var create = func(root *os.Root, name string) (io.WriteCloser, error) {
	return root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// Put writes r to its key under the directory. os.Root keeps a key or a
// symlink from reaching outside it.
func (d Dir) Put(ctx context.Context, r evidence.Record) error {
	err := d.put(ctx, r)
	if err != nil {
		return fmt.Errorf("store evidence %s: %w", r.Key, err)
	}
	return nil
}

func (d Dir) put(ctx context.Context, r evidence.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(string(d))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(path.Dir(r.Key), 0o750); err != nil {
		return err
	}
	f, err := create(root, r.Key)
	if errors.Is(err, fs.ErrExist) {
		return sameContent(root, r)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(r.Data)
	if err := errors.Join(err, f.Close()); err != nil {
		// A partial record would block the retry.
		return errors.Join(err, root.Remove(r.Key))
	}
	return nil
}

// sameContent returns nil when the file at r's key already holds r.
func sameContent(root *os.Root, r evidence.Record) error {
	have, err := root.ReadFile(r.Key)
	if err != nil {
		return err
	}
	if !bytes.Equal(have, r.Data) {
		return sink.ErrConflict
	}
	return nil
}
