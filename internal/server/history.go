package server

import (
	"net/http"
	"strconv"

	"homelab-hud/internal/httpx"
)

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history_unavailable", "history store not configured")
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			httpx.WriteError(w, http.StatusBadRequest, "bad_limit", "limit must be 1..500")
			return
		}
		limit = n
	}
	events, err := s.st.Events(limit)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "history_error", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleHistoryInterfaces(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history_unavailable", "history store not configured")
		return
	}
	h, err := s.st.InterfaceHistory(r.URL.Query().Get("window"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_window", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h)
}

func (s *Server) handleHistoryHost(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history_unavailable", "history store not configured")
		return
	}
	h, err := s.st.HostHistory(r.URL.Query().Get("window"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_window", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h)
}
