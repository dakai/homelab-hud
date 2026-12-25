package server

import (
	"net/http"
	"strings"

	"homelab-hud/internal/httpx"
	"homelab-hud/internal/registry"
)

func (s *Server) handleListRegistry(w http.ResponseWriter, r *http.Request) {
	if s.reg == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": []registry.Entry{}})
		return
	}
	entries := s.reg.List()
	if entries == nil {
		entries = []registry.Entry{}
	}
	out := map[string]any{"entries": entries}
	if err := s.reg.Err(); err != nil {
		out["error"] = err.Error()
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpsertRegistryPath(w http.ResponseWriter, r *http.Request) {
	// PUT by id: reuse the upsert handler but pin the id from the path.
	s.upsertRegistry(w, r, strings.TrimSpace(r.PathValue("id")))
}

func (s *Server) handleUpsertRegistry(w http.ResponseWriter, r *http.Request) {
	s.upsertRegistry(w, r, "")
}

func (s *Server) upsertRegistry(w http.ResponseWriter, r *http.Request, pinID string) {
	if s.reg == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "registry_unavailable", "registry not configured")
		return
	}
	var e registry.Entry
	if !decodeBody(w, r, &e) {
		return
	}
	if pinID != "" {
		e.ID = pinID
	}
	saved, err := s.reg.Upsert(e)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_entry", err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "registry.upsert", saved.ID, "ok", map[string]any{"host": saved.Host, "port": saved.Port})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entry": saved})
}

func (s *Server) handleDeleteRegistry(w http.ResponseWriter, r *http.Request) {
	if s.reg == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "registry_unavailable", "registry not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	deleted, err := s.reg.Delete(id)
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "entry not found")
		return
	}
	s.audit(r, actorName(principalFrom(r)), "registry.delete", deleted.ID, "ok", map[string]any{"host": deleted.Host})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": deleted})
}
