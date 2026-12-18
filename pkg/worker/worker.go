package worker

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/artifact"
	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/filecache"
)

type Worker struct {
	id        api.WorkerID
	log       *zap.Logger
	heartbeat *api.HeartbeatClient
	remote    *filecache.Client
	files     *filecache.Cache
	artifacts *artifact.Cache
	handler   *http.ServeMux
}

func New(
	workerID api.WorkerID,
	coordinatorEndpoint string,
	log *zap.Logger,
	fileCache *filecache.Cache,
	artifacts *artifact.Cache,
) *Worker {
	handler := http.NewServeMux()
	artifact.NewHandler(log, artifacts).Register(handler)
	return &Worker{
		id:        workerID,
		log:       log,
		heartbeat: api.NewHeartbeatClient(log, coordinatorEndpoint),
		remote:    filecache.NewClient(log, coordinatorEndpoint),
		files:     fileCache,
		artifacts: artifacts,
		handler:   handler,
	}
}

func (w *Worker) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.handler.ServeHTTP(rw, r)
}

func (w *Worker) Run(ctx context.Context) error {
	req := api.HeartbeatRequest{WorkerID: w.id, FreeSlots: 1}
	if err := w.artifacts.Range(func(id build.ID) error {
		req.AddedArtifacts = append(req.AddedArtifacts, id)
		return nil
	}); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	defer jobs.Wait()
	defer cancel()
	done := make(chan jobCompletion, 1)
	for ctx.Err() == nil {
		resp, err := w.heartbeat.Heartbeat(ctx, &req)
		if err != nil {
			if ctx.Err() == nil {
				w.log.Warn("heartbeat failed", zap.Error(err))
			}
		} else {
			req.FinishedJob = nil
			req.AddedArtifacts = nil
			if len(resp.JobsToRun) > req.FreeSlots {
				return fmt.Errorf("coordinator assigned %d jobs to %d free slots", len(resp.JobsToRun), req.FreeSlots)
			}
			for id, job := range resp.JobsToRun {
				job.ID = id
				req.FreeSlots = 0
				req.RunningJobs = []build.ID{id}
				jobs.Add(1)
				go func() {
					defer jobs.Done()
					done <- w.runJob(ctx, job)
				}()
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case completed := <-done:
			req.RunningJobs = nil
			req.FreeSlots = 1
			req.FinishedJob = append(req.FinishedJob, completed.result)
			req.AddedArtifacts = append(req.AddedArtifacts, completed.artifacts...)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return ctx.Err()
}
