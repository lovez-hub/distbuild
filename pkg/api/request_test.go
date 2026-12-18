package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestReadOneRequest(t *testing.T) {
	for _, body := range []string{"", "null", "{} {}", "{} trailing"} {
		r := httptest.NewRequest(http.MethodPost, "/build", strings.NewReader(body))
		w := httptest.NewRecorder()
		require.False(t, readRequest(zap.NewNop(), w, r, &BuildRequest{}), "body %q", body)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
	r := httptest.NewRequest(http.MethodPost, "/heartbeat", strings.NewReader("{\"WorkerID\":\"worker\"}\n "))
	var req HeartbeatRequest
	require.True(t, readRequest(zap.NewNop(), httptest.NewRecorder(), r, &req))
	require.Equal(t, WorkerID("worker"), req.WorkerID)
}
