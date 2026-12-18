package artifact

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/lovez-hub/distbuild/pkg/build"
)

var (
	ErrNotFound    = errors.New("artifact not found")
	ErrExists      = errors.New("artifact exists")
	ErrWriteLocked = errors.New("artifact is locked for write")
	ErrReadLocked  = errors.New("artifact is locked for read")
)

type Cache struct {
	tmpDir    string
	cacheDir  string
	outputDir string

	mu          sync.Mutex
	writeLocked map[build.ID]struct{}
	readLocked  map[build.ID]int
	waiters     map[build.ID]chan struct{}
}

func NewCache(root string) (*Cache, error) {
	tmpDir := filepath.Join(root, "tmp")

	if err := os.RemoveAll(tmpDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(tmpDir, 0777); err != nil {
		return nil, err
	}

	cacheDir := filepath.Join(root, "c")
	if err := os.MkdirAll(cacheDir, 0777); err != nil {
		return nil, err
	}

	for i := 0; i < 256; i++ {
		d := hex.EncodeToString([]byte{uint8(i)})
		if err := os.MkdirAll(filepath.Join(cacheDir, d), 0777); err != nil {
			return nil, err
		}
	}

	return &Cache{
		tmpDir:      tmpDir,
		cacheDir:    cacheDir,
		outputDir:   filepath.Join(root, "job-output"),
		writeLocked: make(map[build.ID]struct{}),
		readLocked:  make(map[build.ID]int),
		waiters:     make(map[build.ID]chan struct{}),
	}, nil
}

func (c *Cache) readLock(id build.ID) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.writeLocked[id]; ok {
		return ErrWriteLocked
	}

	c.readLocked[id]++
	return nil
}

func (c *Cache) readUnlock(id build.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.readLocked[id]--
	if c.readLocked[id] == 0 {
		delete(c.readLocked, id)
		c.notify(id)
	}
}

func (c *Cache) tryWriteLock(id build.ID, remove bool) error {
	_, err := os.Stat(filepath.Join(c.cacheDir, id.Path()))
	if !os.IsNotExist(err) && err != nil {
		return err
	} else if err == nil && !remove {
		return ErrExists
	}

	if _, ok := c.writeLocked[id]; ok {
		return ErrWriteLocked
	}
	if c.readLocked[id] > 0 {
		return ErrReadLocked
	}

	c.writeLocked[id] = struct{}{}
	return nil
}

func (c *Cache) notify(id build.ID) {
	if ch := c.waiters[id]; ch != nil {
		close(ch)
		delete(c.waiters, id)
	}
}

func (c *Cache) writeLock(id build.ID, remove bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tryWriteLock(id, remove)
}

func (c *Cache) writeUnlock(id build.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.writeLocked, id)
	c.notify(id)
}

func (c *Cache) Range(artifactFn func(artifact build.ID) error) error {
	shards, err := os.ReadDir(c.cacheDir)
	if err != nil {
		return err
	}

	for _, shard := range shards {
		dirs, err := os.ReadDir(filepath.Join(c.cacheDir, shard.Name()))
		if err != nil {
			return err
		}

		for _, d := range dirs {
			var id build.ID
			if err := id.UnmarshalText([]byte(d.Name())); err != nil {
				return fmt.Errorf("invalid artifact name: %w", err)
			}

			if err := artifactFn(id); err != nil {
				return err
			}
		}
	}

	return nil
}

func (c *Cache) Remove(artifact build.ID) error {
	if err := c.writeLock(artifact, true); err != nil {
		return err
	}
	defer c.writeUnlock(artifact)

	if err := os.RemoveAll(filepath.Join(c.outputDir, artifact.String())); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(c.cacheDir, artifact.Path()))
}

func (c *Cache) Create(artifact build.ID) (path string, commit, abort func() error, err error) {
	if err = c.writeLock(artifact, false); err != nil {
		return
	}

	return c.createLocked(artifact)
}

func (c *Cache) CreateContext(ctx context.Context, id build.ID) (string, func() error, func() error, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", nil, nil, err
		}
		c.mu.Lock()
		err := c.tryWriteLock(id, false)
		if err != ErrWriteLocked && err != ErrReadLocked {
			c.mu.Unlock()
			if err != nil {
				return "", nil, nil, err
			}
			return c.createLocked(id)
		}
		ch := c.waiters[id]
		if ch == nil {
			ch = make(chan struct{})
			c.waiters[id] = ch
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", nil, nil, ctx.Err()
		case <-ch:
		}
	}
}

func (c *Cache) createLocked(artifact build.ID) (path string, commit, abort func() error, err error) {
	path = filepath.Join(c.tmpDir, artifact.String())
	if err = os.Mkdir(path, 0777); err != nil {
		c.writeUnlock(artifact)
		return
	}

	var once sync.Once
	finish := func(publish bool) error {
		err := os.ErrClosed
		once.Do(func() {
			defer c.writeUnlock(artifact)
			if !publish {
				err = os.RemoveAll(path)
				return
			}
			err = os.Rename(path, filepath.Join(c.cacheDir, artifact.Path()))
			if err != nil {
				err = errors.Join(err, os.RemoveAll(path))
			}
		})
		return err
	}
	abort = func() error { return finish(false) }
	commit = func() error { return finish(true) }

	return
}

func (c *Cache) Get(artifact build.ID) (path string, unlock func(), err error) {
	if err = c.readLock(artifact); err != nil {
		return
	}

	path = filepath.Join(c.cacheDir, artifact.Path())
	if _, err = os.Stat(path); err != nil {
		c.readUnlock(artifact)

		if os.IsNotExist(err) {
			err = ErrNotFound
		}
		return
	}

	unlock = sync.OnceFunc(func() { c.readUnlock(artifact) })
	return
}
