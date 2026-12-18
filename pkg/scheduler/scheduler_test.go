package scheduler

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/build"
)

func TestConcurrentSchedulingAndRetry(t *testing.T) {
	s := NewScheduler(zap.NewNop(), Config{}, time.After)
	defer s.Stop()
	spec := &api.JobSpec{Job: build.Job{ID: build.NewID()}}
	var wg sync.WaitGroup
	var jobs [16]*PendingJob
	for i := range jobs {
		wg.Go(func() { jobs[i] = s.ScheduleJob(spec) })
	}
	wg.Wait()
	for _, job := range jobs {
		require.Same(t, jobs[0], job)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	first := s.PickJob(ctx, "one")
	require.Same(t, jobs[0], first)
	require.Same(t, first, s.UnreportedJob("one", nil))
	require.Nil(t, s.UnreportedJob("one", []build.ID{spec.ID}))
	failure := &api.JobResult{ID: spec.ID, ExitCode: 1}
	require.True(t, s.OnJobComplete("one", spec.ID, failure))
	require.False(t, s.OnJobComplete("one", spec.ID, failure))
	<-first.Finished
	require.Same(t, failure, first.Result)
	_, ok := s.LocateArtifact(spec.ID)
	require.False(t, ok)

	retry := s.ScheduleJob(spec)
	require.NotSame(t, first, retry)
	require.Same(t, retry, s.PickJob(ctx, "two"))
	require.True(t, s.OnJobComplete("two", spec.ID, &api.JobResult{ID: spec.ID}))
	<-retry.Finished
	require.Same(t, retry, s.ScheduleJob(spec))
	owner, ok := s.LocateArtifact(spec.ID)
	require.True(t, ok)
	require.Equal(t, api.WorkerID("two"), owner)
	s.Stop()
	after := s.ScheduleJob(spec)
	require.NotNil(t, after.Result.Error)
}

func TestStopAndCancel(t *testing.T) {
	s := NewScheduler(zap.NewNop(), Config{}, time.After)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	job := s.ScheduleJob(&api.JobSpec{Job: build.Job{ID: build.NewID()}})
	require.Nil(t, s.PickJob(ctx, "one"))
	require.Same(t, job, s.PickJob(t.Context(), "one"))
	wait := make(chan *PendingJob, 1)
	go func() { wait <- s.PickJob(t.Context(), "two") }()
	s.Stop()
	s.Stop()
	select {
	case got := <-wait:
		require.Nil(t, got)
	case <-time.After(time.Second):
		t.Fatal("blocked worker after stop")
	}
	select {
	case <-job.Finished:
		require.NotNil(t, job.Result.Error)
	default:
		t.Fatal("job still pending after stop")
	}
}
