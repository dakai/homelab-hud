package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"homelab-hud/internal/config"
	"homelab-hud/internal/httpx"
	"homelab-hud/internal/txn"
)

var backupNamePattern = regexp.MustCompile(`^backup-\d{8}-\d{6}(-\d+)?\.tar\.gz$`)

func (s *Server) backupsDir() string {
	return filepath.Join(s.site.DataDir, "backups")
}

type backupFile struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	CreatedAt string `json:"createdAt"`
}

// backupSources maps archive names to source paths. history.db is added
// separately (consistent copy). The mihomo config (secret-bearing) is
// deliberately NOT included.
func (s *Server) backupSources() map[string]string {
	out := map[string]string{}
	if s.configPath != "" {
		out["site.json"] = s.configPath
	}
	out["auth.json"] = filepath.Join(s.site.DataDir, "auth.json")
	out["registry.json"] = filepath.Join(s.site.DataDir, "registry.json")
	out["smb.conf"] = smbConfPath
	if p := s.site.LAN.DHCP.StaticHostsFile; p != "" {
		out["lan-hosts.conf"] = p
	}
	return out
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	name := "backup-" + s.now().In(s.site.Location()).Format("20060102-150405") + ".tar.gz"
	finalPath := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(finalPath); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("backup-%s-%d.tar.gz", s.now().In(s.site.Location()).Format("20060102-150405"), i)
		finalPath = filepath.Join(dir, name)
	}
	tmpPath := finalPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	cleanup := func() { _ = os.Remove(tmpPath) }
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	manifest := map[string]any{"createdAt": s.now().UTC().Format(time.RFC3339), "files": map[string]any{}}
	addFile := func(arcName, srcPath string) error {
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		if err := tw.WriteHeader(&tar.Header{Name: arcName, Mode: 0o600, Size: int64(len(raw)), ModTime: time.Now()}); err != nil {
			return err
		}
		if _, err := tw.Write(raw); err != nil {
			return err
		}
		manifest["files"].(map[string]any)[arcName] = map[string]any{"size": len(raw), "sha256": hex.EncodeToString(sum[:])}
		return nil
	}
	for arcName, src := range s.backupSources() {
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := addFile(arcName, src); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
			return
		}
	}
	// Consistent history.db copy.
	tmpDB := filepath.Join(dir, ".history-copy.db")
	_ = os.Remove(tmpDB)
	if s.st != nil {
		if err := s.st.BackupTo(tmpDB); err == nil {
			_ = addFile("history.db", tmpDB)
			_ = os.Remove(tmpDB)
		}
	}
	rawMan, _ := json.MarshalIndent(manifest, "", "  ")
	_ = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(rawMan)), ModTime: time.Now()})
	_, _ = tw.Write(rawMan)
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		_ = f.Close()
		cleanup()
		httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	_ = gz.Close()
	if err := f.Close(); err != nil {
		cleanup()
		httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		cleanup()
		httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	info, _ := os.Stat(finalPath)
	sum := sha256.Sum256(nil)
	if raw, err := os.ReadFile(finalPath); err == nil {
		sum = sha256.Sum256(raw)
	}
	s.audit(r, actorName(principalFrom(r)), "system.backup.create", name, "ok", map[string]any{"size": info.Size()})
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"name": name, "sizeBytes": info.Size(), "sha256": hex.EncodeToString(sum[:]),
	})
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(s.backupsDir())
	out := []backupFile{}
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !backupNamePattern.MatchString(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			out = append(out, backupFile{Name: e.Name(), SizeBytes: info.Size(), CreatedAt: info.ModTime().Format(time.RFC3339)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"backups": out})
}

func (s *Server) backupPath(name string) (string, bool) {
	if !backupNamePattern.MatchString(name) {
		return "", false
	}
	return filepath.Join(s.backupsDir(), name), true
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	path, ok := s.backupPath(r.PathValue("name"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "bad_name", "invalid backup name")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "backup not found")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "backup_error", err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "system.backup.download", filepath.Base(path), "ok", nil)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(path)))
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), f)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	path, ok := s.backupPath(r.PathValue("name"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "bad_name", "invalid backup name")
		return
	}
	if err := os.Remove(path); err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "backup not found")
		return
	}
	s.audit(r, actorName(principalFrom(r)), "system.backup.delete", filepath.Base(path), "ok", nil)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// restoreTargets maps archive names to live paths.
func (s *Server) restoreTargets() map[string]string {
	out := map[string]string{}
	if s.configPath != "" {
		out["site.json"] = s.configPath
	}
	out["auth.json"] = filepath.Join(s.site.DataDir, "auth.json")
	out["registry.json"] = filepath.Join(s.site.DataDir, "registry.json")
	out["smb.conf"] = smbConfPath
	if p := s.site.LAN.DHCP.StaticHostsFile; p != "" {
		out["lan-hosts.conf"] = p
	}
	return out
}

type restoreRequest struct {
	Backup string `json:"backup"`
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	var req restoreRequest
	if !decodeBody(w, r, &req) {
		return
	}
	path, ok := s.backupPath(req.Backup)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "bad_name", "invalid backup name")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "backup not found")
		return
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_backup", "not a gzip file")
		return
	}
	defer gz.Close()
	targets := s.restoreTargets()
	contents := map[string][]byte{}
	var skipped []string
	tr := tar.NewReader(gz)
	total := int64(0)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_backup", err.Error())
			return
		}
		name := filepath.Clean(hdr.Name)
		if strings.Contains(name, "..") || filepath.IsAbs(name) {
			httpx.WriteError(w, http.StatusBadRequest, "bad_backup", "unsafe entry "+hdr.Name)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(tr, 64<<20))
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_backup", err.Error())
			return
		}
		total += int64(len(raw))
		if total > 128<<20 {
			httpx.WriteError(w, http.StatusBadRequest, "bad_backup", "backup too large")
			return
		}
		if _, ok := targets[name]; ok {
			contents[name] = raw
		} else {
			skipped = append(skipped, name)
		}
	}
	if len(contents) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "bad_backup", "no restorable files in backup")
		return
	}
	// Pre-validate payloads before opening the transaction.
	if raw, ok := contents["site.json"]; ok {
		if _, err := config.Parse(raw); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_site", "site.json in backup is invalid: "+err.Error())
			return
		}
	}
	if raw, ok := contents["auth.json"]; ok {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_auth", "auth.json in backup is invalid")
			return
		}
	}
	if raw, ok := contents["registry.json"]; ok {
		var m struct {
			Entries []any `json:"entries"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_registry", "registry.json in backup is invalid")
			return
		}
	}
	var files []txn.FileChange
	applied := []string{}
	for name, raw := range contents {
		files = append(files, txn.FileChange{Path: targets[name], Content: raw})
		applied = append(applied, name)
	}
	sort.Strings(applied)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	p := s.runWrite(w, r, "system.restore", req.Backup, txn.Spec{
		Kind: "restore", Description: "restore backup " + req.Backup, Scope: "system:write",
		Files:      files,
		RestoreCmd: []string{"sh", "-c", "kill -HUP $(cat " + s.dhcpPidPath() + ") 2>/dev/null; systemctl reload smbd 2>/dev/null; true"},
		Validate: func(ctx context.Context, staged map[string]string) error {
			for target, p := range staged {
				switch filepath.Base(target) {
				case "lan-hosts.conf":
					if _, err := s.execCmd(ctx, 10*time.Second, "/usr/sbin/dnsmasq", "--test", "--conf-file="+p); err != nil {
						return fmt.Errorf("dnsmasq --test on restored hosts: %w", err)
					}
				case "smb.conf":
					out, err := s.execCmd(ctx, 15*time.Second, "testparm", "-s", p)
					if err != nil {
						return fmt.Errorf("testparm on restored smb.conf: %v: %s", err, strings.TrimSpace(out))
					}
					if strings.Contains(out, "ERROR") {
						return fmt.Errorf("testparm reported an error on restored smb.conf")
					}
				}
			}
			return nil
		},
		Apply: func(ctx context.Context) error {
			_ = s.signalDhcp(ctx)
			_, _ = s.execCmd(ctx, 20*time.Second, "systemctl", "reload", "smbd")
			return nil
		},
	})
	if p != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"ok": true, "pending": pendingJSON(p, s.now()),
			"applied": applied, "skipped": skipped,
			"note": "history.db is not restored by the API; restart the agent to apply site/auth changes.",
		})
	}
}

// --- rescue / guardian status -----------------------------------------------

func (s *Server) handleRescueStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"port":    s.site.RescuePort,
		"pending": nil,
	}
	if s.txnMgr != nil {
		if p, err := s.txnMgr.LoadPending(); err == nil {
			out["pending"] = pendingJSON(p, s.now())
		}
	}
	out["guardian"] = "unknown"
	if out2, err := s.execCmd(r.Context(), 5*time.Second, "systemctl", "show", "-p", "ActiveState", "--value", "homelab-guardian.service"); err == nil {
		out["guardian"] = strings.TrimSpace(out2)
	}
	if s.policyMgr != nil {
		out["policyTableExists"] = s.policyMgr.TableExists(r.Context())
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
