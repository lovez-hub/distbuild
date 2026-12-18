package api

import (
	"net/http"

	"go.uber.org/zap"
)

type HeartbeatHandler struct {
	log     *zap.Logger
	service HeartbeatService
}

func NewHeartbeatHandler(l *zap.Logger, s HeartbeatService) *HeartbeatHandler {
	return &HeartbeatHandler{log: l, service: s}
}

func (h *HeartbeatHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /heartbeat", func(w http.ResponseWriter, r *http.Request) {
		var req HeartbeatRequest
		if !readRequest(h.log, w, r, &req) {
			return
		}
		rsp, err := h.service.Heartbeat(r.Context(), &req)
		writeResponse(h.log, w, rsp, err)
	})
}
