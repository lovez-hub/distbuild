package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"go.uber.org/zap"

	"github.com/lovez-hub/distbuild/pkg/build"
)

type BuildHandler struct {
	log     *zap.Logger
	service Service
}

func NewBuildService(l *zap.Logger, s Service) *BuildHandler {
	return &BuildHandler{log: l, service: s}
}

func (h *BuildHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /build", h.start)
	mux.HandleFunc("POST /signal", h.signal)
}

func requestError(l *zap.Logger, w http.ResponseWriter, code int, err error) {
	l.Debug("request failed", zap.Int("status", code), zap.Error(err))
	http.Error(w, err.Error(), code)
}

func readRequest[T any](l *zap.Logger, w http.ResponseWriter, r *http.Request, value *T) bool {
	l.Debug("received request", zap.String("path", r.URL.Path))
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&value); err != nil {
		requestError(l, w, http.StatusBadRequest, err)
		return false
	}
	if value == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		requestError(l, w, http.StatusBadRequest, errors.New("expected one JSON object"))
		return false
	}
	return true
}

func writeResponse(l *zap.Logger, w http.ResponseWriter, value any, err error) {
	if err != nil {
		requestError(l, w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		l.Debug("writing response failed", zap.Error(err))
	}
}

func (h *BuildHandler) signal(w http.ResponseWriter, r *http.Request) {
	var id build.ID
	if err := id.UnmarshalText([]byte(r.URL.Query().Get("build_id"))); err != nil {
		requestError(h.log, w, http.StatusBadRequest, err)
		return
	}
	var req SignalRequest
	if !readRequest(h.log, w, r, &req) {
		return
	}
	rsp, err := h.service.SignalBuild(r.Context(), id, &req)
	writeResponse(h.log, w, rsp, err)
}

type statusWriter struct {
	w       http.ResponseWriter
	started bool
}

func (s *statusWriter) write(value any) error {
	if err := json.NewEncoder(s.w).Encode(value); err != nil {
		return err
	}
	return http.NewResponseController(s.w).Flush()
}

func (s *statusWriter) Started(rsp *BuildStarted) error {
	if s.started {
		return errors.New("build already started")
	}
	s.started = true
	s.w.Header().Set("Content-Type", "application/x-ndjson")
	return s.write(rsp)
}

func (s *statusWriter) Updated(update *StatusUpdate) error {
	if !s.started {
		return errors.New("build has not started")
	}
	return s.write(update)
}

func (h *BuildHandler) start(w http.ResponseWriter, r *http.Request) {
	var req BuildRequest
	if !readRequest(h.log, w, r, &req) {
		return
	}
	stream := &statusWriter{w: w}
	err := h.service.StartBuild(r.Context(), &req, stream)
	if !stream.started {
		if err == nil {
			err = errors.New("service returned without starting the build")
		}
		requestError(h.log, w, http.StatusInternalServerError, err)
		return
	}
	if err != nil {
		h.log.Debug("build failed", zap.Error(err))
		if err := stream.Updated(&StatusUpdate{BuildFailed: &BuildFailed{Error: err.Error()}}); err != nil {
			h.log.Debug("sending build failure failed", zap.Error(err))
		}
	}
}
