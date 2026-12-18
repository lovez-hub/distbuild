package dist

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lovez-hub/distbuild/pkg/build"
)

func TestInvalidGraphs(t *testing.T) {
	a, b := build.NewID(), build.NewID()
	for name, graph := range map[string]build.Graph{
		"cycle":              {Jobs: []build.Job{{ID: a, Deps: []build.ID{b}}, {ID: b, Deps: []build.ID{a}}}},
		"missing dependency": {Jobs: []build.Job{{ID: a, Deps: []build.ID{b}}}},
		"duplicate job":      {Jobs: []build.Job{{ID: a}, {ID: a}}},
		"missing source":     {Jobs: []build.Job{{ID: a, Inputs: []string{"missing"}}}},
		"escaping path":      {SourceFiles: map[build.ID]string{a: "../file"}},
		"source root":        {SourceFiles: map[build.ID]string{a: "."}},
		"source aliases":     {SourceFiles: map[build.ID]string{a: "x", b: "dir/../x"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := prepareJobs(graph)
			require.Error(t, err)
		})
	}
}

func TestJobInputs(t *testing.T) {
	a, b, file := build.NewID(), build.NewID(), build.NewID()
	graph := build.Graph{
		SourceFiles: map[build.ID]string{file: "./src/a.go"},
		Jobs:        []build.Job{{ID: b, Deps: []build.ID{a}}, {ID: a, Inputs: []string{"src/a.go"}}},
	}
	jobs, err := prepareJobs(graph)
	require.NoError(t, err)
	require.Len(t, jobs, 2)
	require.Equal(t, a, jobs[0].spec.ID)
	require.Equal(t, "src/a.go", jobs[0].spec.SourceFiles[file])
	require.Same(t, jobs[1], jobs[0].dependents[0])
	require.Equal(t, 1, jobs[1].remaining)
}
