package tarstream_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lovez-hub/distbuild/pkg/tarstream"
)

func TestTarStream(t *testing.T) {
	tmpDir := t.TempDir()

	t.Logf("running inside %s", tmpDir)

	from := filepath.Join(tmpDir, "from")
	to := filepath.Join(tmpDir, "to")

	require.NoError(t, os.Mkdir(from, 0777))
	require.NoError(t, os.Mkdir(to, 0777))

	var buf bytes.Buffer

	require.NoError(t, os.Mkdir(filepath.Join(from, "a"), 0777))
	require.NoError(t, os.MkdirAll(filepath.Join(from, "b", "c", "d"), 0777))
	require.NoError(t, os.WriteFile(filepath.Join(from, "a", "x.bin"), []byte("xxx"), 0777))
	require.NoError(t, os.WriteFile(filepath.Join(from, "b", "c", "y.txt"), []byte("yyy"), 0666))

	require.NoError(t, tarstream.Send(from, &buf))

	require.NoError(t, tarstream.Receive(to, &buf))

	checkDir := func(path string) {
		st, err := os.Stat(path)
		require.NoError(t, err)
		require.True(t, st.IsDir())
	}

	checkDir(filepath.Join(to, "a"))
	checkDir(filepath.Join(to, "b", "c", "d"))

	checkFile := func(name string, content []byte) {
		t.Helper()
		path := filepath.Join(to, name)

		st, err := os.Stat(path)
		require.NoError(t, err)

		original, err := os.Stat(filepath.Join(from, name))
		require.NoError(t, err)
		require.Equal(t, original.Mode(), st.Mode())

		b, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, content, b)
	}

	checkFile(filepath.Join("a", "x.bin"), []byte("xxx"))
	checkFile(filepath.Join("b", "c", "y.txt"), []byte("yyy"))
}

func TestArchiveTerminator(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, tarstream.Send(t.TempDir(), &buf))
	require.NoError(t, tarstream.Receive(t.TempDir(), bytes.NewReader(buf.Bytes())))
	for _, size := range []int{0, 512, 1023} {
		require.Error(t, tarstream.Receive(t.TempDir(), bytes.NewReader(buf.Bytes()[:size])))
	}
}
