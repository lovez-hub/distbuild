package artifact_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lovez-hub/distbuild/pkg/artifact"
	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/tarstream"
)

func TestRetryAfterInterruptedDownload(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "data"), []byte("complete"), 0600))
	var archive bytes.Buffer
	require.NoError(t, tarstream.Send(dir, &archive))
	cache := newTestCache(t)
	id := build.NewID()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		data := archive.Bytes()
		if requests.Add(1) == 1 {
			data = data[:len(data)-1024]
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()

	require.ErrorIs(t, artifact.Download(t.Context(), server.URL, cache.Cache, id), io.ErrUnexpectedEOF)
	_, _, err := cache.Get(id)
	require.ErrorIs(t, err, artifact.ErrNotFound)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := artifact.Download(t.Context(), server.URL, cache.Cache, id); err != nil {
				t.Errorf("download failed: %v", err)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(2), requests.Load())
	path, unlock, err := cache.Get(id)
	require.NoError(t, err)
	defer unlock()
	data, err := os.ReadFile(filepath.Join(path, "data"))
	require.NoError(t, err)
	require.Equal(t, "complete", string(data))
}

func TestCacheReaderRelease(t *testing.T) {
	c := newTestCache(t)
	id := build.NewID()
	_, commit, _, err := c.Create(id)
	require.NoError(t, err)
	require.NoError(t, commit())
	_, release, err := c.Get(id)
	require.NoError(t, err)
	_, second, err := c.Get(id)
	require.NoError(t, err)
	release()
	release()
	require.ErrorIs(t, c.Remove(id), artifact.ErrReadLocked)
	second()
	require.NoError(t, c.Remove(id))
}

func TestCancelledCacheWaiter(t *testing.T) {
	cache := newTestCache(t)
	id := build.NewID()
	_, _, abort, err := cache.Create(id)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, _, _, err := cache.CreateContext(ctx, id)
		done <- err
	}()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting for writer: %v", err)
	}
	require.NoError(t, abort())
	_, commit, _, err := cache.CreateContext(t.Context(), id)
	require.NoError(t, err)
	require.NoError(t, commit())
}
