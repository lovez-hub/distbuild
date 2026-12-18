package api

import (
	"context"

	"github.com/lovez-hub/distbuild/pkg/build"
)

type JobResult struct {
	ID build.ID

	Stdout, Stderr []byte

	ExitCode int

	Error *string
}

type WorkerID string

func (w WorkerID) String() string {
	return string(w)
}

type HeartbeatRequest struct {
	WorkerID WorkerID

	RunningJobs []build.ID

	FreeSlots int

	FinishedJob []JobResult

	AddedArtifacts []build.ID
}

type JobSpec struct {
	SourceFiles map[build.ID]string

	Artifacts map[build.ID]WorkerID

	build.Job
}

type HeartbeatResponse struct {
	JobsToRun map[build.ID]JobSpec
}

type HeartbeatService interface {
	Heartbeat(ctx context.Context, req *HeartbeatRequest) (*HeartbeatResponse, error)
}
