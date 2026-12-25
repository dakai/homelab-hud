package server

import (
	"net/http"

	"homelab-hud/internal/httpx"
)

func (s *Server) handleNetwork(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Network(r.Context()))
}

func (s *Server) handleClients(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Clients(r.Context()))
}

func (s *Server) handleProxy(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Proxy(r.Context()))
}

func (s *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Storage(r.Context()))
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Services(r.Context()))
}

func (s *Server) handleHardware(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Hardware(r.Context()))
}

func (s *Server) handleWAN(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.WAN(r.Context()))
}

func (s *Server) handleVnstat(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Vnstat(r.Context()))
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.col.Telemetry(r.Context()))
}
