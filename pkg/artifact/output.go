package artifact

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/lovez-hub/distbuild/pkg/build"
)

type JobOutput struct {
	Stdout, Stderr []byte
}

func (c *Cache) ReadJobOutput(id build.ID) (JobOutput, error) {
	var streams JobOutput
	data, err := os.ReadFile(filepath.Join(c.outputDir, id.String()))
	if err != nil {
		return streams, err
	}
	err = json.Unmarshal(data, &streams)
	return streams, err
}

func (c *Cache) WriteJobOutput(id build.ID, streams JobOutput) error {
	_, unlock, err := c.Get(id)
	if err != nil {
		return err
	}
	defer unlock()

	if err := os.MkdirAll(c.outputDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(c.tmpDir, "job-output-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if err := errors.Join(json.NewEncoder(f).Encode(streams), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(c.outputDir, id.String()))
}
