package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"homelab-hud/internal/httpx"
)

// MCP is a stateless Streamable-HTTP JSON-RPC endpoint (no server-generated
// session id, no SSE stream). It is read-only in M3: every tool wraps a
// collector snapshot. Auth is closed unless auth is enabled, and callers need
// a session or a token with the read or mcp scope.

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

var emptySchema = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)

func mcpTools() []mcpTool {
	defs := []struct{ name, desc string }{
		{"get_health", "Agent health, version and uptime."},
		{"get_overview", "Host facts, site summary and live section snapshots."},
		{"get_network", "Interfaces, ports, routes, neighbors and DNS/DHCP status."},
		{"get_clients", "Known LAN clients merged from DHCP leases, static hosts, neighbors and proxy usage."},
		{"get_proxy", "mihomo controller status, groups, rules and connection totals."},
		{"get_storage", "Disks, mounts, SMART health and Samba shares."},
		{"get_services", "Running systemd units, listening sockets and Tailscale status."},
		{"get_hardware", "Temperatures, CPU frequency/governor and package power."},
		{"get_wan", "WAN addresses, default routes and reachability probes."},
		{"get_telemetry", "Latest cheap 1s telemetry snapshot (CPU, memory, interface rates)."},
		{"get_vnstat", "vnstat totals, today and this-month bytes per interface."},
		{"get_timeline", "Recent timeline events (WAN, interface, proxy, client changes)."},
		{"get_registry", "Host service registry entries configured by the owner."},
	}
	out := make([]mcpTool, len(defs))
	for i, d := range defs {
		out[i] = mcpTool{Name: d.name, Description: d.desc, InputSchema: emptySchema}
	}
	return out
}

func (s *Server) mcpCallTool(r *http.Request, name string) (any, error) {
	ctx := r.Context()
	switch name {
	case "get_health":
		return map[string]any{
			"status":        "ok",
			"version":       versionString(),
			"uptimeSeconds": int64(s.now().Sub(s.started).Seconds()),
			"time":          s.now().In(s.site.Location()).Format("2006-01-02T15:04:05Z07:00"),
		}, nil
	case "get_overview":
		return s.buildOverview(ctx), nil
	case "get_network":
		return s.col.Network(ctx), nil
	case "get_clients":
		return s.col.Clients(ctx), nil
	case "get_proxy":
		return s.col.Proxy(ctx), nil
	case "get_storage":
		return s.col.Storage(ctx), nil
	case "get_services":
		return s.col.Services(ctx), nil
	case "get_hardware":
		return s.col.Hardware(ctx), nil
	case "get_wan":
		return s.col.WAN(ctx), nil
	case "get_telemetry":
		return s.col.Telemetry(ctx), nil
	case "get_vnstat":
		return s.col.Vnstat(ctx), nil
	case "get_timeline":
		if s.st == nil {
			return map[string]any{"events": []any{}}, nil
		}
		events, err := s.st.Events(100)
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": events}, nil
	case "get_registry":
		if s.reg == nil {
			return map[string]any{"entries": []any{}}, nil
		}
		return map[string]any{"entries": s.reg.List()}, nil
	}
	return nil, errUnknownTool(name)
}

type unknownToolError struct{ name string }

func (e unknownToolError) Error() string { return "unknown tool: " + e.name }
func errUnknownTool(name string) error   { return unknownToolError{name: name} }

func writeRPC(w http.ResponseWriter, status int, id json.RawMessage, result any) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	body := map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
	httpx.WriteJSON(w, status, body)
}

func writeRPCError(w http.ResponseWriter, status int, id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	body := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	}
	httpx.WriteJSON(w, status, body)
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	// MCP is closed unless auth is explicitly enabled (plan §10), even when
	// the REST API is running with auth disabled.
	if s.auth == nil || s.auth.Disabled() || s.auth.Locked() {
		httpx.WriteError(w, http.StatusForbidden, "mcp_disabled", "MCP is closed: enable authentication first")
		return
	}
	p := principalFrom(r)
	if p == nil || !(p.HasScope("mcp") || p.HasScope("read")) {
		httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "MCP requires a session or a token with the mcp or read scope")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST JSON-RPC requests to /mcp")
		return
	}
	var req mcpRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	if err := dec.Decode(&req); err != nil {
		writeRPCError(w, http.StatusBadRequest, nil, -32700, "parse error: "+err.Error())
		return
	}
	// Notifications have no id and get no reply.
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		pv := params.ProtocolVersion
		if pv == "" {
			pv = "2025-06-18"
		}
		writeRPC(w, http.StatusOK, req.ID, map[string]any{
			"protocolVersion": pv,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "homelab-hud", "version": versionString()},
		})
	case "ping":
		writeRPC(w, http.StatusOK, req.ID, map[string]any{})
	case "tools/list":
		writeRPC(w, http.StatusOK, req.ID, map[string]any{"tools": mcpTools()})
	case "tools/call":
		var params struct {
			Name      string `json:"name"`
			Arguments any    `json:"arguments"`
		}
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				writeRPCError(w, http.StatusOK, req.ID, -32602, "invalid params: "+err.Error())
				return
			}
		}
		result, err := s.mcpCallTool(r, params.Name)
		if err != nil {
			if _, ok := err.(unknownToolError); ok {
				writeRPCError(w, http.StatusOK, req.ID, -32602, err.Error())
				return
			}
			writeRPC(w, http.StatusOK, req.ID, map[string]any{
				"content": []any{map[string]any{"type": "text", "text": "error: " + err.Error()}},
				"isError": true,
			})
			return
		}
		raw, _ := json.Marshal(result)
		s.audit(r, actorName(p), "mcp.call", params.Name, "ok", nil)
		writeRPC(w, http.StatusOK, req.ID, map[string]any{
			"content":           []any{map[string]any{"type": "text", "text": string(raw)}},
			"structuredContent": result,
		})
	default:
		if strings.HasPrefix(req.Method, "notifications/") {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeRPCError(w, http.StatusOK, req.ID, -32601, "method not found: "+req.Method)
	}
}

const llmsText = `# homelab-hud

Local homelab dashboard agent. The REST API lives under /api/v1 and MCP
tools are exposed at POST /mcp (stateless Streamable HTTP, JSON-RPC 2.0).

Authentication: a web session cookie or "Authorization: Bearer <token>".
Tokens are scoped (read, mcp, audit:read, registry:write, proxy:write,
policy:write, admin). MCP is closed unless authentication is enabled.
Write operations other than registry/token management arrive in a later
release behind snapshot/validate/apply/confirm transactions; treat all
MCP tools in this release as read-only.

REST (all GET, scope read): /api/v1/health (public), /api/v1/overview,
/api/v1/network, /api/v1/clients, /api/v1/proxy, /api/v1/storage,
/api/v1/services, /api/v1/hardware, /api/v1/wan, /api/v1/vnstat,
/api/v1/telemetry, /api/v1/timeline, /api/v1/history/interfaces,
/api/v1/history/host, /api/v1/registry. SSE: /api/v1/stream.
Audit (scope audit:read): /api/v1/audit.

MCP tools: get_health, get_overview, get_network, get_clients, get_proxy,
get_storage, get_services, get_hardware, get_wan, get_telemetry,
get_vnstat, get_timeline, get_registry.

Errors use {"error":{"code","message"}}. Secrets (proxy controller
secret, password hashes, raw tokens) are never returned.
`

func (s *Server) handleLLMsTxt(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, llmsText)
}
