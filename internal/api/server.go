package api

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"runova/internal/store"
)

const healthWait = 3 * time.Second

// Check probes one dependency. It returns a short detail (a version) or the reason it is down.
type Check func(ctx context.Context) (detail string, err error)

// Health holds the probes behind GET /api/server; a nil probe reports "not configured" as down.
type Health struct {
	Docker, Caddy, Postgres Check
}

type depStatus struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *server) probe(ctx context.Context, c Check) depStatus {
	if c == nil {
		return depStatus{Error: "Tidak dikonfigurasi"}
	}
	ctx, cancel := context.WithTimeout(ctx, healthWait)
	defer cancel()
	detail, err := c(ctx)
	if err != nil {
		return depStatus{Error: err.Error()}
	}
	return depStatus{OK: true, Version: detail}
}

type serverStatus struct {
	Docker depStatus `json:"docker"`
	Caddy  struct {
		depStatus
		Domains int `json:"domains"`
	} `json:"caddy"`
	Postgres struct {
		depStatus
		Databases int `json:"databases"`
	} `json:"postgres"`
	Host struct {
		Hostname string `json:"hostname"`
		OS       string `json:"os"`
		Arch     string `json:"arch"`
		CPUs     int    `json:"cpus"`
		// LoadAvg is /proc/loadavg's 1, 5 and 15 minute run-queue averages; null when unreadable.
		// CPU is shared by every app, so this is the CPU figure, not an allocation.
		LoadAvg []float64 `json:"load_avg"`
		// MemUsedMB is what the host uses (MemTotal − MemAvailable); MemAllocMB what apps were given.
		MemTotalMB  int `json:"mem_total_mb"`
		MemUsedMB   int `json:"mem_used_mb"`
		MemAllocMB  int `json:"mem_alloc_mb"`
		DiskTotalMB int `json:"disk_total_mb"`
		DiskUsedMB  int `json:"disk_used_mb"`
		// AppDiskAllocMB is the disk given to apps, AppDiskApps how many apps have a disk size
		// (older apps may have none), AppDiskUsedBytes what all workspaces held at the last scans.
		AppDiskAllocMB   int   `json:"app_disk_alloc_mb"`
		AppDiskApps      int   `json:"app_disk_apps"`
		AppDiskUsedBytes int64 `json:"app_disk_used_bytes"`
		// LocalIP is the machine's LAN address; IPAccess where app IP ports are linked.
		LocalIP  string   `json:"local_ip"`
		IPAccess IPAccess `json:"ip_access"`
	} `json:"host"`
	Apps struct {
		Total   int `json:"total"`
		Running int `json:"running"`
		Stopped int `json:"stopped"`
		Failed  int `json:"failed"`
	} `json:"apps"`
	// ImagesAllowlist and ImageMaxMB are the image deploy policy; ImagesBytes is
	// the size of the images the apps run.
	ImagesAllowlist []string `json:"images_allowlist"`
	ImageMaxMB      int      `json:"image_max_mb"`
	ImagesBytes     int64    `json:"images_bytes"`
}

// serverStatus reports dependency health, host capacity and what the apps have allocated.
// A dependency that is down is data, not an error: the answer is still 200.
func (s *server) serverStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var out serverStatus

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); out.Docker = s.probe(ctx, s.health.Docker) }()
	go func() { defer wg.Done(); out.Caddy.depStatus = s.probe(ctx, s.health.Caddy) }()
	go func() { defer wg.Done(); out.Postgres.depStatus = s.probe(ctx, s.health.Postgres) }()
	wg.Wait()

	domains, err := s.store.AllDomains(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	out.Caddy.Domains = len(domains)
	dbList, err := s.store.AllDatabases(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	out.Postgres.Databases = len(dbList)

	list, err := s.store.AllApps(ctx)
	if err != nil {
		serverError(w, r, err)
		return
	}
	for _, a := range list {
		out.Apps.Total++
		out.Host.MemAllocMB += a.MemoryMB
		out.Host.AppDiskAllocMB += a.DiskMB
		if a.DiskMB > 0 {
			out.Host.AppDiskApps++
		}
		out.Host.AppDiskUsedBytes += a.DiskUsedBytes
		switch a.Status {
		case store.AppRunning, store.AppStarting, store.AppDeploying:
			out.Apps.Running++
		case store.AppFailed:
			out.Apps.Failed++
		default:
			out.Apps.Stopped++
		}
	}

	if out.ImagesBytes, err = s.imagesBytes(ctx, list); err != nil {
		serverError(w, r, err)
		return
	}
	out.ImagesAllowlist = []string{}
	if settings, err := s.store.Settings(ctx); err == nil {
		out.ImagesAllowlist, out.ImageMaxMB = settings.ImagesAllowlist, settings.ImageMaxMB
		out.Host.IPAccess = ipAccess(settings.PublicIP, interfaceAddrs())
		out.Host.LocalIP = out.Host.IPAccess.LocalIP
	}
	out.Host.Hostname, _ = os.Hostname()
	out.Host.OS = osName()
	out.Host.Arch = runtime.GOOS + "/" + runtime.GOARCH
	out.Host.CPUs = runtime.NumCPU()
	out.Host.MemTotalMB, out.Host.MemUsedMB = memInfoMB()
	out.Host.LoadAvg = loadAvg()
	out.Host.DiskTotalMB, out.Host.DiskUsedMB = diskInfoMB(s.dataDir)
	writeJSON(w, http.StatusOK, out)
}

func diskInfoMB(dir string) (total, used int) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return 0, 0
	}
	total = int(int64(fs.Blocks) * int64(fs.Bsize) >> 20)
	free := int(int64(fs.Bfree) * int64(fs.Bsize) >> 20)
	return total, total - free
}

// osName is PRETTY_NAME from os-release, or the OS name when unreadable.
func osName() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return runtime.GOOS
}

// memInfoMB reads MemTotal and MemTotal − MemAvailable from /proc/meminfo; zeros when unavailable.
func memInfoMB() (total, used int) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	var avail int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok || (key != "MemTotal" && key != "MemAvailable") {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		kb, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		if key == "MemTotal" {
			total = kb >> 10
		} else {
			avail = kb >> 10
		}
	}
	if total == 0 {
		return 0, 0
	}
	return total, max(total-avail, 0)
}

// loadAvg reads the 1, 5 and 15 minute load averages from /proc/loadavg; nil when unavailable.
func loadAvg() []float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return nil
	}
	fields := strings.Fields(string(b))
	if len(fields) < 3 {
		return nil
	}
	out := make([]float64, 3)
	for i := range out {
		if out[i], err = strconv.ParseFloat(fields[i], 64); err != nil {
			return nil
		}
	}
	return out
}

// info is the part of the server settings every signed-in user needs: the
// upload limit for the wizard, the runtimes on offer and the address of the server.
func (s *server) info(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.Settings(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	acc := ipAccess(v.PublicIP, interfaceAddrs())
	writeJSON(w, http.StatusOK, struct {
		UploadLimitMB int             `json:"upload_limit_mb"`
		PublicIP      string          `json:"public_ip"`
		IPAccessHost  string          `json:"ip_access_host"`
		IPAccessLocal bool            `json:"ip_access_local"`
		Runtimes      map[string]bool `json:"runtimes"`
		PanelDomain   string          `json:"panel_domain"`
		DBXEnabled    bool            `json:"dbx_enabled"`
	}{v.UploadLimitMB, v.PublicIP, acc.Host, acc.Local, v.Runtimes, v.PanelDomain, v.DBXEnabled})
}
