package filecache

import (
	"errors"
	"io"
	"net/http"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/build"
)

type Handler struct {
	log   *zap.Logger
	cache *Cache
}

func NewHandler(l *zap.Logger, cache *Cache) *Handler {
	return &Handler{log: l, cache: cache}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /file", h.serve)
	mux.HandleFunc("PUT /file", h.serve)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	var id build.ID
	if err := id.UnmarshalText([]byte(r.URL.Query().Get("id"))); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.log.Debug("file request", zap.String("method", r.Method), zap.Stringer("id", id))
	if r.Method == http.MethodPut {
		if err := h.put(r, id); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	path, unlock, err := h.cache.Get(id)
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
		return
	}
	defer unlock()
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
}

func (h *Handler) put(r *http.Request, id build.ID) error {
	w, abort, err := h.cache.writeContext(r.Context(), id)
	if errors.Is(err, ErrExists) {
		_, err := io.Copy(io.Discard, r.Body)
		return err
	}
	if err != nil {
		return err
	}
	return store(w, abort, r.Body)
}
