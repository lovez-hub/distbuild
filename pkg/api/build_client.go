package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/build"
)

type rpcClient struct {
	log      *zap.Logger
	endpoint string
}

func (c *rpcClient) post(ctx context.Context, path string, value any) (io.ReadCloser, error) {
	c.log.Debug("sending request", zap.String("path", path))
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		message, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s: %s: %s", path, resp.Status, strings.TrimSpace(string(message)))
	}
	return resp.Body, nil
}

func (c *rpcClient) call(ctx context.Context, path string, req, rsp any) error {
	body, err := c.post(ctx, path, req)
	if err != nil {
		c.log.Debug("request failed", zap.Error(err))
		return err
	}
	defer func() { _ = body.Close() }()
	if err := json.NewDecoder(body).Decode(rsp); err != nil {
		c.log.Debug("invalid response", zap.String("path", path), zap.Error(err))
		return err
	}
	return nil
}

type BuildClient struct{ rpcClient }

func NewBuildClient(l *zap.Logger, endpoint string) *BuildClient {
	return &BuildClient{rpcClient{log: l, endpoint: strings.TrimRight(endpoint, "/")}}
}

type statusReader struct {
	io.ReadCloser
	decoder *json.Decoder
}

func (r *statusReader) Next() (*StatusUpdate, error) {
	var update StatusUpdate
	if err := r.decoder.Decode(&update); err != nil {
		return nil, err
	}
	return &update, nil
}

func (c *BuildClient) StartBuild(ctx context.Context, request *BuildRequest) (*BuildStarted, StatusReader, error) {
	body, err := c.post(ctx, "/build", request)
	if err != nil {
		c.log.Debug("build request failed", zap.Error(err))
		return nil, nil, err
	}
	r := &statusReader{ReadCloser: body, decoder: json.NewDecoder(body)}
	var started BuildStarted
	if err := r.decoder.Decode(&started); err != nil {
		_ = body.Close()
		c.log.Debug("invalid build response", zap.Error(err))
		return nil, nil, err
	}
	return &started, r, nil
}

func (c *BuildClient) SignalBuild(ctx context.Context, buildID build.ID, signal *SignalRequest) (*SignalResponse, error) {
	var rsp SignalResponse
	if err := c.call(ctx, "/signal?build_id="+buildID.String(), signal, &rsp); err != nil {
		return nil, err
	}
	return &rsp, nil
}
