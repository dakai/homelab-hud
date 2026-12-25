package collect

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Disk struct {
	Name        string   `json:"name"`
	SizeBytes   uint64   `json:"sizeBytes"`
	Type        string   `json:"type"`
	FSType      string   `json:"fstype,omitempty"`
	Mountpoints []string `json:"mountpoints,omitempty"`
	Label       string   `json:"label,omitempty"`
	Model       string   `json:"model,omitempty"`
	Serial      string   `json:"serial,omitempty"`
	Rotational  *bool    `json:"rotational,omitempty"`
	Transport   string   `json:"transport,omitempty"`
	Children    []Disk   `json:"children,omitempty"`
}

type MountUsage struct {
	Mount       string  `json:"mount"`
	Device      string  `json:"device,omitempty"`
	FSType      string  `json:"fstype,omitempty"`
	Mounted     bool    `json:"mounted"`
	TotalBytes  uint64  `json:"totalBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	AvailBytes  uint64  `json:"availBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

type SMARTInfo struct {
	Device         string `json:"device"`
	Model          string `json:"model,omitempty"`
	Passed         *bool  `json:"passed"`
	TempC          *int   `json:"tempC"`
	PowerOnHours   *int64 `json:"powerOnHours"`
	PowerCycles    *int64 `json:"powerCycles,omitempty"`
	PercentageUsed *int   `json:"percentageUsed,omitempty"`
	MediaErrors    *int64 `json:"mediaErrors,omitempty"`
	Error          string `json:"error,omitempty"`
}

type Share struct {
	Name       string   `json:"name"`
	Path       string   `json:"path,omitempty"`
	Comment    string   `json:"comment,omitempty"`
	ReadOnly   bool     `json:"readOnly"`
	GuestOK    bool     `json:"guestOk"`
	ValidUsers []string `json:"validUsers,omitempty"`
}

type StorageSnapshot struct {
	CollectedAt time.Time      `json:"collectedAt"`
	Disks       []Disk         `json:"disks"`
	Mounts      []MountUsage   `json:"mounts"`
	SMART       []SMARTInfo    `json:"smart,omitempty"`
	Shares      []Share        `json:"shares,omitempty"`
	Errors      []CollectError `json:"errors,omitempty"`
}

type lsblkDev struct {
	Name        string     `json:"name"`
	Size        uint64     `json:"size"`
	Type        string     `json:"type"`
	FSType      *string    `json:"fstype"`
	Mountpoints []*string  `json:"mountpoints"`
	Label       *string    `json:"label"`
	Model       *string    `json:"model"`
	Serial      *string    `json:"serial"`
	Rota        *bool      `json:"rota"`
	Tran        *string    `json:"tran"`
	Children    []lsblkDev `json:"children"`
}

func (m *Manager) Storage(ctx context.Context) StorageSnapshot {
	return cacheValue(m, "storage", 15*time.Second, func(context.Context) StorageSnapshot {
		snap := StorageSnapshot{CollectedAt: m.now()}

		out, err := m.exec(ctx, 3*time.Second, "lsblk", "-J", "-b", "-o", "NAME,SIZE,TYPE,FSTYPE,MOUNTPOINTS,LABEL,MODEL,SERIAL,ROTA,TRAN")
		if err != nil {
			snap.Errors = append(snap.Errors, CollectError{Source: "lsblk", Message: err.Error()})
		} else if disks, err := parseLSBLK(out); err != nil {
			snap.Errors = append(snap.Errors, CollectError{Source: "lsblk", Message: err.Error()})
		} else {
			snap.Disks = disks
		}

		mounts, merrs := m.mountUsage()
		snap.Mounts = mounts
		snap.Errors = append(snap.Errors, merrs...)

		for _, st := range m.site.Storage {
			if st.Device == "" {
				continue
			}
			snap.SMART = append(snap.SMART, m.smartInfo(ctx, st.Device))
		}

		if out, err := m.exec(ctx, 3*time.Second, "testparm", "-s"); err != nil {
			snap.Errors = append(snap.Errors, CollectError{Source: "samba", Message: err.Error()})
		} else {
			snap.Shares = parseSambaShares(out)
		}
		return snap
	})
}

func parseLSBLK(raw string) ([]Disk, error) {
	var out struct {
		Blockdevices []lsblkDev `json:"blockdevices"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	disks := make([]Disk, 0, len(out.Blockdevices))
	for _, d := range out.Blockdevices {
		if d.Type == "loop" || strings.HasPrefix(d.Name, "loop") {
			continue
		}
		disks = append(disks, convertLSBLK(d))
	}
	return disks, nil
}

func convertLSBLK(d lsblkDev) Disk {
	out := Disk{Name: d.Name, SizeBytes: d.Size, Type: d.Type}
	if d.FSType != nil {
		out.FSType = *d.FSType
	}
	if d.Label != nil {
		out.Label = *d.Label
	}
	if d.Model != nil {
		out.Model = strings.TrimSpace(*d.Model)
	}
	if d.Serial != nil {
		out.Serial = *d.Serial
	}
	if d.Rota != nil {
		v := *d.Rota
		out.Rotational = &v
	}
	if d.Tran != nil {
		out.Transport = *d.Tran
	}
	for _, mp := range d.Mountpoints {
		if mp != nil && *mp != "" {
			out.Mountpoints = append(out.Mountpoints, *mp)
		}
	}
	for _, c := range d.Children {
		out.Children = append(out.Children, convertLSBLK(c))
	}
	return out
}

func (m *Manager) mountUsage() ([]MountUsage, []CollectError) {
	var out []MountUsage
	var errs []CollectError
	mounts := readProcMounts("/proc/self/mounts")
	for _, st := range m.site.Storage {
		mu := MountUsage{Mount: st.Mount}
		if mi, ok := mounts[st.Mount]; ok {
			mu.Device = mi.device
			mu.FSType = mi.fstype
		}
		var sfs syscall.Statfs_t
		if err := syscall.Statfs(st.Mount, &sfs); err != nil {
			errs = append(errs, CollectError{Source: "statfs:" + st.Mount, Message: err.Error()})
			out = append(out, mu)
			continue
		}
		bsize := uint64(sfs.Bsize)
		total := sfs.Blocks * bsize
		free := sfs.Bfree * bsize
		avail := sfs.Bavail * bsize
		used := total - free
		mu.Mounted = true
		mu.TotalBytes = total
		mu.UsedBytes = used
		mu.AvailBytes = avail
		if used+avail > 0 {
			mu.UsedPercent = float64(used) / float64(used+avail) * 100
		}
		out = append(out, mu)
	}
	return out, errs
}

type mountInfo struct {
	device string
	fstype string
}

func readProcMounts(path string) map[string]mountInfo {
	out := map[string]mountInfo{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		out[unescapeMount(f[1])] = mountInfo{device: f[0], fstype: f[2]}
	}
	return out
}

func unescapeMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

func (m *Manager) smartInfo(ctx context.Context, device string) SMARTInfo {
	parent := parentBlockDevice(device)
	return cacheValue(m, "smart:"+parent, 5*time.Minute, func(context.Context) SMARTInfo {
		si := SMARTInfo{Device: device}
		out, err := m.exec(ctx, 6*time.Second, "smartctl", "-j", "-a", parent)
		if strings.TrimSpace(out) == "" {
			if err != nil {
				si.Error = err.Error()
			} else {
				si.Error = "empty smartctl output"
			}
			return si
		}
		if perr := parseSmartJSON(out, &si); perr != nil {
			si.Error = perr.Error()
		}
		// A non-zero smartctl exit code can still carry valid JSON (bitmask);
		// keep the parsed data.
		_ = err
		return si
	})
}

// parentBlockDevice maps a partition (/dev/nvme0n1p2, /dev/sda1) to its whole
// disk so smartctl is pointed at the controller.
func parentBlockDevice(dev string) string {
	base := filepath.Base(dev)
	dir := filepath.Dir(dev)
	if strings.HasPrefix(base, "nvme") || strings.HasPrefix(base, "mmcblk") {
		if i := strings.LastIndex(base, "p"); i > 0 && i == len(base)-2 {
			return filepath.Join(dir, base[:i])
		}
		return dev
	}
	trimmed := strings.TrimRight(base, "0123456789")
	if trimmed != "" && trimmed != base {
		return filepath.Join(dir, trimmed)
	}
	return dev
}

func parseSmartJSON(raw string, out *SMARTInfo) error {
	var j struct {
		ModelName   string `json:"model_name"`
		SmartStatus *struct {
			Passed *bool `json:"passed"`
		} `json:"smart_status"`
		Temperature *struct {
			Current *int `json:"current"`
		} `json:"temperature"`
		PowerOnTime *struct {
			Hours *int64 `json:"hours"`
		} `json:"power_on_time"`
		PowerCycleCount *int64 `json:"power_cycle_count"`
		NVMe            *struct {
			Temperature    *int   `json:"temperature"`
			PercentageUsed *int   `json:"percentage_used"`
			PowerOnHours   *int64 `json:"power_on_hours"`
			MediaErrors    *int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
		AtaAttributes *struct {
			Table []struct {
				ID  int `json:"id"`
				Raw *struct {
					Value *int64 `json:"value"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
	}
	if err := json.Unmarshal([]byte(raw), &j); err != nil {
		return err
	}
	out.Model = j.ModelName
	if j.SmartStatus != nil {
		out.Passed = j.SmartStatus.Passed
	}
	if j.Temperature != nil {
		out.TempC = j.Temperature.Current
	}
	if j.PowerOnTime != nil {
		out.PowerOnHours = j.PowerOnTime.Hours
	}
	if j.PowerCycleCount != nil {
		out.PowerCycles = j.PowerCycleCount
	}
	if j.NVMe != nil {
		if out.TempC == nil {
			out.TempC = j.NVMe.Temperature
		}
		if out.PowerOnHours == nil {
			out.PowerOnHours = j.NVMe.PowerOnHours
		}
		out.PercentageUsed = j.NVMe.PercentageUsed
		out.MediaErrors = j.NVMe.MediaErrors
	}
	if out.PowerOnHours == nil && j.AtaAttributes != nil {
		for _, a := range j.AtaAttributes.Table {
			if a.ID == 9 && a.Raw != nil && a.Raw.Value != nil {
				v := *a.Raw.Value
				out.PowerOnHours = &v
			}
		}
	}
	return nil
}

func parseSambaShares(text string) []Share {
	var out []Share
	var cur *Share
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") {
			continue
		}
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			name := strings.TrimSuffix(strings.TrimPrefix(t, "["), "]")
			if strings.EqualFold(name, "global") {
				cur = nil
				continue
			}
			out = append(out, Share{Name: name})
			cur = &out[len(out)-1]
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch k {
		case "path":
			cur.Path = v
		case "comment":
			cur.Comment = v
		case "read only":
			cur.ReadOnly = strings.EqualFold(v, "yes")
		case "guest ok":
			cur.GuestOK = strings.EqualFold(v, "yes")
		case "valid users":
			cur.ValidUsers = strings.Fields(strings.ReplaceAll(v, ",", " "))
		}
	}
	return out
}
