package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// handleStream pushes a telemetry event every second plus clients (5s) and
// proxy (2s) snapshots. It is read-only and has no timeout beyond the client
// connection.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	hello, _ := json.Marshal(map[string]string{
		"time": s.now().In(s.site.Location()).Format(time.RFC3339),
	})
	fmt.Fprintf(w, "event: hello\ndata: %s\n\n", hello)
	flusher.Flush()

	ctx := r.Context()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var lastClients, lastProxy time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := s.now()
			writeSSE(w, "telemetry", s.col.Telemetry(ctx))
			if now.Sub(lastClients) >= 5*time.Second {
				lastClients = now
				writeSSE(w, "clients", s.col.Clients(ctx))
			}
			if now.Sub(lastProxy) >= 2*time.Second {
				lastProxy = now
				writeSSE(w, "proxy", s.col.Proxy(ctx))
			}
			flusher.Flush()
		}
	}
}

func writeSSE(w io.Writer, event string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
}
