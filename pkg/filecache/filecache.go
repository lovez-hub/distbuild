package filecache

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/lovez-hub/distbuild/pkg/artifact"
	"github.com/lovez-hub/distbuild/pkg/build"
)

var (
	ErrNotFound    = errors.New("file not found")
	ErrExists      = errors.New("file exists")
	ErrWriteLocked = errors.New("file is locked for write")
	ErrReadLocked  = errors.New("file is locked for read")
)

const fileName = "file"

func convertErr(err error) error {
	switch {
	case errors.Is(err, artifact.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, artifact.ErrExists):
		return ErrExists
	case errors.Is(err, artifact.ErrWriteLocked):
		return ErrWriteLocked
	case errors.Is(err, artifact.ErrReadLocked):
		return ErrReadLocked
	default:
		return err
	}
}

type Cache struct {
	cache *artifact.Cache
}

func New(rootDir string) (*Cache, error) {
	cache, err := artifact.NewCache(rootDir)
	if err != nil {
		return nil, err
	}

	c := &Cache{cache: cache}
	return c, nil
}

func (c *Cache) Range(fileFn func(file build.ID) error) error {
	return c.cache.Range(fileFn)
}

func (c *Cache) Remove(file build.ID) error {
	return convertErr(c.cache.Remove(file))
}

type fileWriter struct {
	f      *os.File
	commit func() error
	abort  func() error
}

func (f *fileWriter) Write(p []byte) (int, error) {
	return f.f.Write(p)
}

func (f *fileWriter) Close() error {
	if err := f.f.Close(); err != nil {
		return errors.Join(err, f.abort())
	}
	return f.commit()
}

func (c *Cache) Write(file build.ID) (w io.WriteCloser, abort func() error, err error) {
	return openWriter(c.cache.Create(file))
}

func (c *Cache) writeContext(ctx context.Context, id build.ID) (io.WriteCloser, func() error, error) {
	return openWriter(c.cache.CreateContext(ctx, id))
}

func openWriter(path string, commit, abortDir func() error, err error) (io.WriteCloser, func() error, error) {
	if err != nil {
		return nil, nil, convertErr(err)
	}

	f, err := os.Create(filepath.Join(path, fileName))
	if err != nil {
		return nil, nil, errors.Join(err, abortDir())
	}

	w := &fileWriter{f: f, commit: commit, abort: abortDir}
	abort := func() error { return errors.Join(f.Close(), abortDir()) }
	return w, abort, nil
}

func (c *Cache) Get(file build.ID) (path string, unlock func(), err error) {
	root, unlock, err := c.cache.Get(file)
	path = filepath.Join(root, fileName)
	err = convertErr(err)
	return
}
