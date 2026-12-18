package worker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/lovez-hub/distbuild/pkg/api"
	"github.com/lovez-hub/distbuild/pkg/artifact"
	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/filecache"
)

type jobCompletion struct {
	result    api.JobResult
	artifacts []build.ID
}

func (w *Worker) runJob(ctx context.Context, spec api.JobSpec) jobCompletion {
	result := api.JobResult{ID: spec.ID}
	var added []build.ID
	err := w.execute(ctx, &spec, &added, &result)
	if err != nil {
		message := err.Error()
		result.Error = &message
		result.ExitCode = -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
		}
	} else {
		added = append(added, spec.ID)
	}
	return jobCompletion{result: result, artifacts: added}
}

func (w *Worker) execute(ctx context.Context, spec *api.JobSpec, added *[]build.ID, result *api.JobResult) error {
	output, commit, abort, err := w.artifacts.CreateContext(ctx, spec.ID)
	if errors.Is(err, artifact.ErrExists) {
		return w.replayOutput(ctx, spec, added, result)
	}
	if err != nil {
		return err
	}
	if err := w.buildInto(ctx, spec, output, added, result); err != nil {
		return errors.Join(err, abort())
	}
	if err := commit(); err != nil {
		return err
	}
	return w.artifacts.WriteJobOutput(spec.ID, artifact.JobOutput{Stdout: result.Stdout, Stderr: result.Stderr})
}

func (w *Worker) replayOutput(ctx context.Context, spec *api.JobSpec, added *[]build.ID, result *api.JobResult) error {
	streams, err := w.artifacts.ReadJobOutput(spec.ID)
	if err == nil {
		result.Stdout, result.Stderr = streams.Stdout, streams.Stderr
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	output, err := os.MkdirTemp("", "distbuild-output-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(output) }()
	if err := w.buildInto(ctx, spec, output, added, result); err != nil {
		return err
	}
	return w.artifacts.WriteJobOutput(spec.ID, artifact.JobOutput{Stdout: result.Stdout, Stderr: result.Stderr})
}

func (w *Worker) buildInto(ctx context.Context, spec *api.JobSpec, output string, added *[]build.ID, result *api.JobResult) error {
	sources, err := os.MkdirTemp("", "distbuild-src-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(sources) }()
	for id, name := range spec.SourceFiles {
		if !filepath.IsLocal(name) {
			return fmt.Errorf("invalid source path %q", name)
		}
		if err := w.copySource(ctx, id, filepath.Join(sources, name)); err != nil {
			return fmt.Errorf("prepare source %s: %w", name, err)
		}
	}

	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	jobCtx := build.JobContext{SourceDir: sources, OutputDir: output, Deps: make(map[build.ID]string)}
	for _, id := range spec.Deps {
		path, unlock, err := w.dependency(ctx, id, spec.Artifacts[id], added)
		if err != nil {
			return fmt.Errorf("prepare dependency %s: %w", id, err)
		}
		defer unlock()
		jobCtx.Deps[id], err = filepath.Abs(path)
		if err != nil {
			return err
		}
	}
	var stdout, stderr bytes.Buffer
	err = runCommands(ctx, jobCtx, spec.Cmds, &stdout, &stderr)
	result.Stdout, result.Stderr = stdout.Bytes(), stderr.Bytes()
	return err
}

func (w *Worker) dependency(ctx context.Context, id build.ID, owner api.WorkerID, added *[]build.ID) (string, func(), error) {
	path, unlock, err := w.artifacts.Get(id)
	if !errors.Is(err, artifact.ErrNotFound) {
		return path, unlock, err
	}
	if owner == "" {
		return "", nil, fmt.Errorf("no worker has artifact %s", id)
	}
	if err := artifact.Download(ctx, owner.String(), w.artifacts, id); err != nil {
		return "", nil, err
	}
	*added = append(*added, id)
	return w.artifacts.Get(id)
}

func (w *Worker) copySource(ctx context.Context, id build.ID, destination string) error {
	path, unlock, err := w.files.Get(id)
	if errors.Is(err, filecache.ErrNotFound) {
		if err := w.remote.Download(ctx, w.files, id); err != nil {
			return err
		}
		path, unlock, err = w.files.Get(id)
	}
	if err != nil {
		return err
	}
	defer unlock()
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func runCommands(ctx context.Context, jobCtx build.JobContext, commands []build.Cmd, stdout, stderr io.Writer) error {
	for _, source := range commands {
		if err := ctx.Err(); err != nil {
			return err
		}
		cmd, err := source.Render(jobCtx)
		if err != nil {
			return err
		}
		dir := cmd.WorkingDirectory
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(jobCtx.SourceDir, dir)
		}
		switch {
		case len(cmd.Exec) > 0:
			process := exec.CommandContext(ctx, cmd.Exec[0], cmd.Exec[1:]...)
			process.Dir = dir
			process.Env = append([]string{}, cmd.Environ...)
			process.Stdout, process.Stderr = stdout, stderr
			process.WaitDelay = time.Second
			err = process.Run()
		case cmd.CatOutput != "":
			path := cmd.CatOutput
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			err = os.WriteFile(path, []byte(cmd.CatTemplate), 0644)
		default:
			return errors.New("empty build command")
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
