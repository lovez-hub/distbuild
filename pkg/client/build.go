package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/filecache"
)

type Client struct {
	builds    *api.BuildClient
	files     *filecache.Client
	sourceDir string
}

func NewClient(
	l *zap.Logger,
	apiEndpoint string,
	sourceDir string,
) *Client {
	return &Client{
		builds:    api.NewBuildClient(l, apiEndpoint),
		files:     filecache.NewClient(l, apiEndpoint),
		sourceDir: sourceDir,
	}
}

type BuildListener interface {
	OnJobStdout(jobID build.ID, stdout []byte) error
	OnJobStderr(jobID build.ID, stderr []byte) error

	OnJobFinished(jobID build.ID) error
	OnJobFailed(jobID build.ID, code int, error string) error
}

func (c *Client) Build(ctx context.Context, graph build.Graph, lsn BuildListener) error {
	started, stream, err := c.builds.StartBuild(ctx, &api.BuildRequest{Graph: graph})
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()

	for _, id := range started.MissingFiles {
		name, ok := graph.SourceFiles[id]
		if !ok || !filepath.IsLocal(name) {
			return fmt.Errorf("invalid source path %q for %s", name, id)
		}
		if err := c.files.Upload(ctx, id, filepath.Join(c.sourceDir, name)); err != nil {
			return fmt.Errorf("upload %s: %w", name, err)
		}
	}
	_, err = c.builds.SignalBuild(ctx, started.ID, &api.SignalRequest{UploadDone: &api.UploadDone{}})
	if err != nil {
		return err
	}
	return readResults(stream, lsn)
}

func readResults(stream api.StatusReader, lsn BuildListener) error {
	for {
		update, err := stream.Next()
		if errors.Is(err, io.EOF) {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if update.JobFinished != nil && lsn != nil {
			if err := notify(lsn, update.JobFinished); err != nil {
				return err
			}
		}
		if update.BuildFailed != nil {
			return errors.New(update.BuildFailed.Error)
		}
		if update.BuildFinished != nil {
			return nil
		}
	}
}

func notify(lsn BuildListener, result *api.JobResult) error {
	if len(result.Stdout) > 0 {
		if err := lsn.OnJobStdout(result.ID, result.Stdout); err != nil {
			return err
		}
	}
	if len(result.Stderr) > 0 {
		if err := lsn.OnJobStderr(result.ID, result.Stderr); err != nil {
			return err
		}
	}
	if result.Error != nil {
		return lsn.OnJobFailed(result.ID, result.ExitCode, *result.Error)
	}
	if result.ExitCode != 0 {
		return lsn.OnJobFailed(result.ID, result.ExitCode, fmt.Sprintf("exit code %d", result.ExitCode))
	}
	return lsn.OnJobFinished(result.ID)
}
