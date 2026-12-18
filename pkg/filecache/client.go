package filecache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/build"
)

type Client struct {
	log      *zap.Logger
	endpoint string
}

func NewClient(l *zap.Logger, endpoint string) *Client {
	return &Client{log: l, endpoint: strings.TrimRight(endpoint, "/")}
}

func (c *Client) request(ctx context.Context, method string, id build.ID, body io.Reader) (io.ReadCloser, error) {
	c.log.Debug("transferring file", zap.String("method", method), zap.Stringer("id", id))
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+"/file?id="+id.String(), body)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("%s file %s: %s", method, id, resp.Status)
	}
	return resp.Body, nil
}

func (c *Client) Upload(ctx context.Context, id build.ID, localPath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	body, err := c.request(ctx, http.MethodPut, id, f)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	_, err = io.Copy(io.Discard, body)
	return err
}

func (c *Client) Download(ctx context.Context, localCache *Cache, id build.ID) error {
	w, abort, err := localCache.writeContext(ctx, id)
	if errors.Is(err, ErrExists) {
		return nil
	}
	if err != nil {
		return err
	}
	body, err := c.request(ctx, http.MethodGet, id, nil)
	if err != nil {
		return errors.Join(err, abort())
	}
	defer func() { _ = body.Close() }()
	return store(w, abort, body)
}

func store(w io.WriteCloser, abort func() error, r io.Reader) error {
	if _, err := io.Copy(w, r); err != nil {
		return errors.Join(err, abort())
	}
	return w.Close()
}
