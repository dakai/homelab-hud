package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"homelab-hud/internal/httpx"
	"homelab-hud/internal/policy"
	"homelab-hud/internal/store"
)

func normalizeMAC(s string) (string, error) {
	mac, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	return strings.ToLower(mac.String()), nil
}

func (s *Server) handlePolicyGet(w http.ResponseWriter, r *http.Request) {
	if s.policyMgr == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "policy_unavailable", "device policy not configured")
		return
	}
	devices, err := s.policyMgr.Evaluate(r.Context(), s.now())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "policy_error", err.Error())
		return
	}
	// Attach stored schedule/quota detail for the editor.
	stored, _ := s.st.PolicyList()
	byMAC := map[string]store.PolicyDevice{}
	for _, d := range stored {
		byMAC[strings.ToLower(d.MAC)] = d
	}
	out := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		m := map[string]any{
			"mac": d.MAC, "name": d.Name, "ips": d.IPs,
			"paused": d.Paused, "scheduleActive": d.ScheduleActive,
			"quotaBlocked": d.QuotaBlocked, "effectivePaused": d.EffectivePaused,
			"dailyQuotaBytes": d.DailyQuota, "todayUsedBytes": d.TodayUsed,
			"schedule": []store.ScheduleWindow{},
		}
		if sd, ok := byMAC[d.MAC]; ok && sd.Schedule() != nil {
			m["schedule"] = sd.Schedule()
		}
		out = append(out, m)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"devices":     out,
		"table":       policy.TableName,
		"tableExists": s.policyMgr.TableExists(r.Context()),
	})
}

type policyPutRequest struct {
	Paused          *bool                   `json:"paused,omitempty"`
	Schedule        *[]store.ScheduleWindow `json:"schedule,omitempty"`
	DailyQuotaBytes *int64                  `json:"dailyQuotaBytes,omitempty"`
}

func (s *Server) handlePolicyPut(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) || s.policyMgr == nil || s.st == nil {
		if s.policyMgr == nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, "policy_unavailable", "device policy not configured")
		}
		return
	}
	mac, err := normalizeMAC(r.PathValue("mac"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_mac", "invalid MAC address")
		return
	}
	var req policyPutRequest
	if !decodeBody(w, r, &req) {
		return
	}
	// Load existing row and patch.
	dev := store.PolicyDevice{MAC: mac}
	for _, d := range listPolicyOrEmpty(s) {
		if strings.EqualFold(d.MAC, mac) {
			dev = d
			dev.MAC = mac
			break
		}
	}
	if req.Paused != nil {
		dev.Paused = *req.Paused
	}
	if req.Schedule != nil {
		if err := policy.ValidateSchedule(*req.Schedule); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_schedule", err.Error())
			return
		}
		raw, _ := json.Marshal(*req.Schedule)
		dev.ScheduleJSON = string(raw)
	}
	if req.DailyQuotaBytes != nil {
		if *req.DailyQuotaBytes < 0 || *req.DailyQuotaBytes > (16<<40) {
			httpx.WriteError(w, http.StatusBadRequest, "bad_quota", "dailyQuotaBytes out of range")
			return
		}
		dev.DailyQuota = *req.DailyQuotaBytes
	}
	if err := s.st.PolicyUpsert(dev); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "policy_error", err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "policy.update", mac, "pending", nil)
	_, p, aerr := s.policyMgr.ApplyNow(r.Context(), false)
	if aerr != nil {
		// Stored but not applied yet (e.g. another transaction pending);
		// the 30s ticker will apply it. Surface honestly.
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"ok": true, "mac": mac, "applied": false, "warning": aerr.Error(),
		})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok": true, "mac": mac, "applied": true, "pending": pendingJSON(p, s.now()),
	})
}

func listPolicyOrEmpty(s *Server) []store.PolicyDevice {
	if s.st == nil {
		return nil
	}
	list, _ := s.st.PolicyList()
	return list
}

func (s *Server) handlePolicyDelete(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) || s.policyMgr == nil || s.st == nil {
		if s.policyMgr == nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, "policy_unavailable", "device policy not configured")
		}
		return
	}
	mac, err := normalizeMAC(r.PathValue("mac"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_mac", "invalid MAC address")
		return
	}
	if err := s.st.PolicyDelete(mac); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "policy_error", err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "policy.delete", mac, "pending", nil)
	_, p, aerr := s.policyMgr.ApplyNow(r.Context(), false)
	if aerr != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "mac": mac, "applied": false, "warning": aerr.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "mac": mac, "applied": true, "pending": pendingJSON(p, s.now())})
}

func (s *Server) handlePolicyLiftAll(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) || s.policyMgr == nil || s.st == nil {
		if s.policyMgr == nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, "policy_unavailable", "device policy not configured")
		}
		return
	}
	day := s.now().In(s.site.Location()).Format("2006-01-02")
	if err := s.st.PolicySetAllPaused(false); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "policy_error", err.Error())
		return
	}
	_ = s.st.QuotaResetDay(day)
	// Recovery action: apply immediately without a confirm window
	// (lifting blocks is the fail-safe direction).
	_, p, aerr := s.policyMgr.ApplyNow(r.Context(), true)
	if aerr != nil {
		s.audit(r, actorName(principalFrom(r)), "policy.lift_all", "", "failed", map[string]any{"error": aerr.Error()})
		httpx.WriteError(w, http.StatusBadGateway, "apply_failed", fmt.Sprint(aerr))
		return
	}
	s.audit(r, actorName(principalFrom(r)), "policy.lift_all", "", "ok", map[string]any{"txn": p.ID})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
