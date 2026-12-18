package dist

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/build"
)

type buildJob struct {
	spec       api.JobSpec
	remaining  int
	dependents []*buildJob
}

func prepareJobs(graph build.Graph) ([]*buildJob, error) {
	sources := make(map[string]build.ID, len(graph.SourceFiles))
	for id, path := range graph.SourceFiles {
		path = filepath.Clean(path)
		if path == "." || !filepath.IsLocal(path) {
			return nil, fmt.Errorf("invalid source path %q", path)
		}
		if _, exists := sources[path]; exists {
			return nil, fmt.Errorf("duplicate source path %q", path)
		}
		sources[path] = id
	}
	index := make(map[build.ID]*buildJob, len(graph.Jobs))
	jobs := make([]*buildJob, 0, len(graph.Jobs))
	for _, job := range build.TopSort(graph.Jobs) {
		if _, exists := index[job.ID]; exists {
			return nil, fmt.Errorf("duplicate job %s", job.ID)
		}
		node := &buildJob{}
		for _, dep := range job.Deps {
			parent := index[dep]
			if parent == nil {
				return nil, fmt.Errorf("missing or cyclic dependency %s in job %s", dep, job.ID)
			}
			parent.dependents = append(parent.dependents, node)
		}
		files := make(map[build.ID]string, len(job.Inputs))
		for _, path := range job.Inputs {
			path = filepath.Clean(path)
			id, ok := sources[path]
			if !ok {
				return nil, fmt.Errorf("job %s requires unknown input %q", job.ID, path)
			}
			files[id] = path
		}
		node.spec = api.JobSpec{Job: job, SourceFiles: files, Artifacts: make(map[build.ID]api.WorkerID, len(job.Deps))}
		node.remaining = len(job.Deps)
		index[job.ID] = node
		jobs = append(jobs, node)
	}
	return jobs, nil
}

type jobCompletion struct {
	job    *buildJob
	result *api.JobResult
}

func (d jobCompletion) report(w api.StatusWriter) error {
	if err := w.Updated(&api.StatusUpdate{JobFinished: d.result}); err != nil {
		return err
	}
	if d.result.Error != nil {
		return fmt.Errorf("job %s: %s", d.job.spec.ID, *d.result.Error)
	}
	if d.result.ExitCode != 0 {
		return fmt.Errorf("job %s exited with code %d", d.job.spec.ID, d.result.ExitCode)
	}
	return nil
}

func (c *Coordinator) schedule(ctx context.Context, job *buildJob, completed chan<- jobCompletion) {
	pending := c.scheduler.ScheduleJob(&job.spec)
	go func() {
		select {
		case <-ctx.Done():
		case <-pending.Finished:
			completed <- jobCompletion{job, pending.Result}
		}
	}()
}

func (c *Coordinator) runBuild(ctx context.Context, jobs []*buildJob, w api.StatusWriter) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	completed := make(chan jobCompletion, len(jobs))
	for _, job := range jobs {
		if job.remaining == 0 {
			c.schedule(ctx, job, completed)
		}
	}
	for range jobs {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case done := <-completed:
			if err := done.report(w); err != nil {
				return err
			}
			owner, _ := c.scheduler.LocateArtifact(done.job.spec.ID)
			for _, child := range done.job.dependents {
				child.spec.Artifacts[done.job.spec.ID] = owner
				child.remaining--
				if child.remaining == 0 {
					c.schedule(ctx, child, completed)
				}
			}
		}
	}
	return w.Updated(&api.StatusUpdate{BuildFinished: &api.BuildFinished{}})
}
