package dist

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/filecache"
	"github.com/lovez-hub/distbuild/pkg/scheduler"
)

type Coordinator struct {
	mux       *http.ServeMux
	files     *filecache.Cache
	scheduler *scheduler.Scheduler
	ctx       context.Context
	cancel    context.CancelFunc

	mu      sync.Mutex
	uploads map[build.ID]chan struct{}
}

func NewCoordinator(log *zap.Logger, fileCache *filecache.Cache) *Coordinator {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Coordinator{
		mux:       http.NewServeMux(),
		files:     fileCache,
		scheduler: scheduler.NewScheduler(log, scheduler.Config{}, time.After),
		ctx:       ctx,
		cancel:    cancel,
		uploads:   make(map[build.ID]chan struct{}),
	}
	api.NewBuildService(log, c).Register(c.mux)
	api.NewHeartbeatHandler(log, c).Register(c.mux)
	filecache.NewHandler(log, fileCache).Register(c.mux)
	return c
}

func (c *Coordinator) Stop() {
	c.cancel()
	c.scheduler.Stop()
}

func (c *Coordinator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mux.ServeHTTP(w, r)
}

func (c *Coordinator) Heartbeat(ctx context.Context, req *api.HeartbeatRequest) (*api.HeartbeatResponse, error) {
	if req.WorkerID == "" {
		return nil, errors.New("missing worker ID")
	}
	for _, id := range req.AddedArtifacts {
		c.scheduler.RecordArtifact(req.WorkerID, id)
	}
	for i := range req.FinishedJob {
		result := &req.FinishedJob[i]
		c.scheduler.OnJobComplete(req.WorkerID, result.ID, result)
	}

	response := &api.HeartbeatResponse{}

	if len(req.FinishedJob) > 0 {
		return response, ctx.Err()
	}
	if req.FreeSlots > 0 {
		job := c.scheduler.UnreportedJob(req.WorkerID, req.RunningJobs)
		if job == nil {
			wait, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
			defer cancel()
			job = c.scheduler.PickJob(wait, req.WorkerID)
		}
		if job != nil {
			response.JobsToRun = map[build.ID]api.JobSpec{job.Job.ID: *job.Job}
		}
	}
	return response, ctx.Err()
}

func (c *Coordinator) missingFiles(files map[build.ID]string) ([]build.ID, error) {
	var missing []build.ID
	for id := range files {
		_, unlock, err := c.files.Get(id)
		switch {
		case err == nil:
			unlock()
		case errors.Is(err, filecache.ErrNotFound), errors.Is(err, filecache.ErrWriteLocked):
			missing = append(missing, id)
		default:
			return nil, err
		}
	}
	return missing, nil
}

func (c *Coordinator) StartBuild(ctx context.Context, req *api.BuildRequest, w api.StatusWriter) error {
	jobs, err := prepareJobs(req.Graph)
	if err != nil {
		return err
	}
	missing, err := c.missingFiles(req.Graph.SourceFiles)
	if err != nil {
		return err
	}
	id := build.NewID()
	uploaded := make(chan struct{})
	c.mu.Lock()
	c.uploads[id] = uploaded
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.uploads, id)
		c.mu.Unlock()
	}()

	if err := w.Started(&api.BuildStarted{ID: id, MissingFiles: missing}); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-uploaded:
	}
	return c.runBuild(ctx, jobs, w)
}

func (c *Coordinator) SignalBuild(ctx context.Context, id build.ID, signal *api.SignalRequest) (*api.SignalResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if signal.UploadDone == nil {
		return nil, errors.New("expected UploadDone")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	uploaded, ok := c.uploads[id]
	if !ok {
		return nil, fmt.Errorf("unknown build %s", id)
	}
	if uploaded != nil {
		close(uploaded)
		c.uploads[id] = nil
	}
	return &api.SignalResponse{}, nil
}
