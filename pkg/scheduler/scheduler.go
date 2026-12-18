package scheduler

import (
	"context"
	"slices"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/build"
)

type PendingJob struct {
	Job      *api.JobSpec
	Finished chan struct{}
	Result   *api.JobResult
}

type Config struct {
	CacheTimeout time.Duration
	DepsTimeout  time.Duration
}

type Scheduler struct {
	mu        sync.Mutex
	queue     []*PendingJob
	jobs      map[build.ID]*PendingJob
	locations map[build.ID]api.WorkerID
	assigned  map[api.WorkerID]map[build.ID]*PendingJob
	changed   chan struct{}
	stopped   bool
}

func NewScheduler(_ *zap.Logger, _ Config, _ func(time.Duration) <-chan time.Time) *Scheduler {
	return &Scheduler{
		jobs:      make(map[build.ID]*PendingJob),
		locations: make(map[build.ID]api.WorkerID),
		assigned:  make(map[api.WorkerID]map[build.ID]*PendingJob),
		changed:   make(chan struct{}),
	}
}

func (s *Scheduler) RegisterWorker(id api.WorkerID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.register(id)
}

func (s *Scheduler) register(id api.WorkerID) {
	if s.assigned[id] == nil {
		s.assigned[id] = make(map[build.ID]*PendingJob)
	}
}

func (s *Scheduler) LocateArtifact(id build.ID) (api.WorkerID, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	worker, ok := s.locations[id]
	return worker, ok
}

func (s *Scheduler) RecordArtifact(worker api.WorkerID, id build.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.locations[id] = worker
}

func (s *Scheduler) OnJobComplete(worker api.WorkerID, id build.ID, result *api.JobResult) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if result == nil {
		s.locations[id] = worker
		return false
	}
	if result.Error == nil && result.ExitCode == 0 {
		s.locations[id] = worker
	}
	job := s.assigned[worker][id]
	if job == nil {
		return false
	}
	delete(s.assigned[worker], id)
	job.Result = result
	close(job.Finished)
	if result.Error != nil || result.ExitCode != 0 {
		delete(s.jobs, id)
	}
	return true
}

func (s *Scheduler) ScheduleJob(job *api.JobSpec) *PendingJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.jobs[job.ID]; p != nil {
		return p
	}
	p := &PendingJob{Job: job, Finished: make(chan struct{})}
	if s.stopped {
		stopJob(p)
		return p
	}
	s.jobs[job.ID] = p
	s.queue = append(s.queue, p)
	close(s.changed)
	s.changed = make(chan struct{})
	return p
}

func (s *Scheduler) PickJob(ctx context.Context, worker api.WorkerID) *PendingJob {
	for {
		s.mu.Lock()
		if s.stopped || ctx.Err() != nil {
			s.mu.Unlock()
			return nil
		}
		if len(s.queue) > 0 {
			p := s.queue[0]
			s.queue[0] = nil
			s.queue = s.queue[1:]
			s.register(worker)
			s.assigned[worker][p.Job.ID] = p
			s.mu.Unlock()
			return p
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
	}
}

func (s *Scheduler) UnreportedJob(worker api.WorkerID, running []build.ID) *PendingJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, p := range s.assigned[worker] {
		if !slices.Contains(running, id) {
			return p
		}
	}
	return nil
}

func stopJob(p *PendingJob) {
	message := "scheduler stopped"
	p.Result = &api.JobResult{ID: p.Job.ID, Error: &message}
	close(p.Finished)
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.stopped = true
	close(s.changed)
	for _, job := range s.jobs {
		if job.Result == nil {
			stopJob(job)
		}
	}
	clear(s.jobs)
	clear(s.assigned)
	s.queue = nil
}
