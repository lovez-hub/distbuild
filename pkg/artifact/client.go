package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/tarstream"
)

func Download(ctx context.Context, endpoint string, c *Cache, artifactID build.ID) error {
	dir, commit, abort, err := c.CreateContext(ctx, artifactID)
	if errors.Is(err, ErrExists) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "http://" + endpoint
	}
	if err := fetch(ctx, strings.TrimRight(endpoint, "/")+"/artifact?id="+artifactID.String(), dir); err != nil {
		return errors.Join(err, abort())
	}
	return commit()
}

func fetch(ctx context.Context, url, dir string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get artifact: %s", resp.Status)
	}
	if err := tarstream.Receive(dir, resp.Body); err != nil {
		return err
	}

	_, err = io.Copy(io.Discard, resp.Body)
	return err
}
