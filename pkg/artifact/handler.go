package artifact

import (
	"errors"
	"net/http"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/build"
	"github.com/lovez-hub/distbuild/pkg/tarstream"
)

type Handler struct {
	log   *zap.Logger
	cache *Cache
}

func NewHandler(l *zap.Logger, c *Cache) *Handler {
	return &Handler{log: l, cache: c}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /artifact", h.serve)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	var id build.ID
	if err := id.UnmarshalText([]byte(r.URL.Query().Get("id"))); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.log.Debug("serving artifact", zap.Stringer("id", id))
	dir, unlock, err := h.cache.Get(id)
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
		return
	}
	defer unlock()
	w.Header().Set("Content-Type", "application/x-tar")
	if err := tarstream.Send(dir, w); err != nil {
		h.log.Debug("artifact transfer failed", zap.Stringer("id", id), zap.Error(err))

		panic(http.ErrAbortHandler)
	}
}
