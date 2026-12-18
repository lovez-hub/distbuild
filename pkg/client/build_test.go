package client

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/build"
)

type resultListener struct {
	BuildListener
	finished bool
	code     int
	message  string
}

func (l *resultListener) OnJobFinished(build.ID) error {
	l.finished = true
	return nil
}

func (l *resultListener) OnJobFailed(_ build.ID, code int, message string) error {
	l.code, l.message = code, message
	return nil
}

func TestNonZeroExitWithoutMessage(t *testing.T) {
	l := &resultListener{}
	require.NoError(t, notify(l, &api.JobResult{ExitCode: 42}))
	require.False(t, l.finished)
	require.Equal(t, 42, l.code)
	require.NotEmpty(t, l.message)
}
