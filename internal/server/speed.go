package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"homelab-hud/internal/httpx"
	"homelab-hud/internal/speedtest"
	"homelab-hud/internal/store"
)

// tryToolLock takes the single-flight diagnostic lock.
func (s *Server) tryToolLock() (func(), bool) {
	if !s.toolMu.TryLock() {
		return nil, false
	}
	return func() { s.toolMu.Unlock() }, true
}

func (s *Server) recordSpeed(r *http.Request, kind string, res *speedtest.Result, runErr error) {
	if s.st == nil || res == nil {
		return
	}
	detail := ""
	switch {
	case runErr != nil:
		detail = "error: " + runErr.Error()
	case res.Error != "":
		detail = "error: " + res.Error
	default:
		parts := []string{}
		if res.Server != "" {
			parts = append(parts, "server="+res.Server)
		}
		if res.BytesDown > 0 {
			parts = append(parts, "bytesDown="+strconv.FormatInt(res.BytesDown, 10))
		}
		if res.BytesUp > 0 {
			parts = append(parts, "bytesUp="+strconv.FormatInt(res.BytesUp, 10))
		}
		detail = strings.Join(parts, " ")
	}
	_, _ = s.st.InsertSpeedResult(store.SpeedResult{
		TS: s.now(), Kind: kind, Method: res.Method,
		DownMbps: res.DownMbps, UpMbps: res.UpMbps, PingMs: res.PingMs,
		Detail: detail,
	})
}

func (s *Server) handleSpeedtest(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.speed == nil {
			httpx.WriteError(w, 503, "speedtest_unavailable", "speedtest engine not configured")
			return
		}
		if !s.speedMu.TryLock() {
			httpx.WriteError(w, 409, "speedtest_busy", "a speed test is already running")
			return
		}
		defer s.speedMu.Unlock()

		ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
		defer cancel()

		var res *speedtest.Result
		var err error
		switch kind {
		case "wan":
			res, err = s.speed.RunWAN(ctx)
		case "proxy":
			res, err = s.speed.RunProxy(ctx, s.site.Proxy.MixedPort)
		case "lan":
			var body struct {
				Target string `json:"target"`
				Port   int    `json:"port"`
			}
			// Body is optional; ignore decode failures for an empty body.
			_ = decodeJSONQuiet(r, &body)
			target := strings.TrimSpace(body.Target)
			if target != "" && !validToolTarget(target) {
				httpx.WriteError(w, 400, "bad_target", "target must be a hostname or IP address")
				return
			}
			res, err = s.speed.RunLAN(ctx, target, body.Port, s.site.LAN.Gateway)
		}
		if res == nil {
			res = &speedtest.Result{Kind: kind, Method: "failed"}
		}
		if res.Kind == "" {
			res.Kind = kind
		}
		s.recordSpeed(r, kind, res, err)
		if err != nil {
			s.audit(r, actorName(principalFrom(r)), "speedtest."+kind, res.Method, "failed", map[string]any{"error": err.Error()})
			httpx.WriteError(w, 502, "speedtest_failed", err.Error())
			return
		}
		s.audit(r, actorName(principalFrom(r)), "speedtest."+kind, res.Method, "ok", map[string]any{"downloadMbps": res.DownMbps})
		httpx.WriteJSON(w, 200, res)
	}
}

func decodeJSONQuiet(r *http.Request, dst any) bool {
	if r.Body == nil {
		return false
	}
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil
}

func (s *Server) handleSpeedResults(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		httpx.WriteError(w, 503, "store_unavailable", "history store not open")
		return
	}
	kind := r.URL.Query().Get("kind")
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := parseLimit(v); err == nil {
			limit = n
		}
	}
	results, err := s.st.ListSpeedResults(kind, limit)
	if err != nil {
		httpx.WriteError(w, 500, "internal", err.Error())
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"results": results})
}

func parseLimit(v string) (int, error) {
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, errBadLimit
		}
		n = n*10 + int(c-'0')
		if n > 500 {
			break
		}
	}
	return n, nil
}

var errBadLimit = &badLimitError{}

type badLimitError struct{}

func (e *badLimitError) Error() string { return "bad limit" }
