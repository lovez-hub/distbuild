package disttest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/artifact"
	"github.com/lovez-hub/distbuild/pkg/client"
	"github.com/lovez-hub/distbuild/pkg/dist"
	"github.com/lovez-hub/distbuild/pkg/filecache"
	"github.com/lovez-hub/distbuild/pkg/worker"
)

type env struct {
	Ctx         context.Context
	Client      *client.Client
	WorkerCache []*artifact.Cache
}

type Config struct {
	WorkerCount int
}

func newEnv(t *testing.T, config *Config) *env {
	t.Helper()
	t.Cleanup(func() { goleak.VerifyNone(t) })
	log := zap.NewNop()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	endpoint := server.URL + "/coordinator"
	files, err := filecache.New(t.TempDir())
	require.NoError(t, err)
	coordinator := dist.NewCoordinator(log, files)
	t.Cleanup(coordinator.Stop)
	mux.Handle("/coordinator/", http.StripPrefix("/coordinator", coordinator))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	env := &env{Ctx: ctx, Client: client.NewClient(log, endpoint, filepath.Join("testdata", t.Name()))}
	var workers sync.WaitGroup
	t.Cleanup(func() { cancel(); workers.Wait() })
	for i := range config.WorkerCount {
		files, err := filecache.New(t.TempDir())
		require.NoError(t, err)
		outputs, err := artifact.NewCache(t.TempDir())
		require.NoError(t, err)
		prefix := fmt.Sprintf("/worker/%d", i)
		w := worker.New(api.WorkerID(server.URL+prefix), endpoint, log, files, outputs)
		env.WorkerCache = append(env.WorkerCache, outputs)
		mux.Handle(prefix+"/", http.StripPrefix(prefix, w))
		workers.Go(func() {
			if err := w.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("worker stopped: %v", err)
			}
		})
	}
	return env
}
