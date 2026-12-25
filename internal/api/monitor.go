package api

import (
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"

	"runova/internal/store"
)

type networkCounters struct {
	Interface string `json:"interface"`
	RxBytes   uint64 `json:"rx_bytes"`
	TxBytes   uint64 `json:"tx_bytes"`
	RxPackets uint64 `json:"rx_packets"`
	TxPackets uint64 `json:"tx_packets"`
}

func (s *server) serverMonitor(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	counts, err := s.store.MonitorCounts(r.Context(), now)
	if err != nil {
		serverError(w, r, err)
		return
	}
	logins, err := s.store.MonitorLoginHistory(r.Context(), now)
	if err != nil {
		serverError(w, r, err)
		return
	}
	memTotal, memUsed := memInfoMB()
	diskTotal, diskUsed := diskInfoMB(s.dataDir)
	writeJSON(w, http.StatusOK, struct {
		At           int64                          `json:"at"`
		Counts       store.MonitorCounts            `json:"counts"`
		CPUs         int                            `json:"cpus"`
		Load         []float64                      `json:"load"`
		MemTotalMB   int                            `json:"mem_total_mb"`
		MemUsedMB    int                            `json:"mem_used_mb"`
		DiskTotalMB  int                            `json:"disk_total_mb"`
		DiskUsedMB   int                            `json:"disk_used_mb"`
		Network      *networkCounters               `json:"network"`
		LoginHistory [store.MonitorLoginMinutes]int `json:"login_history"`
	}{now.UnixMilli(), counts, runtime.NumCPU(), loadAvg(), memTotal, memUsed, diskTotal, diskUsed, hostNetwork(), logins})
}

// Sample the default interface to avoid counting the same traffic again on Docker bridges.
func hostNetwork() *networkCounters {
	routes, _ := os.ReadFile("/proc/net/route")
	device := defaultInterface(string(routes))
	if device == "" {
		routes, _ := os.ReadFile("/proc/net/ipv6_route")
		for _, line := range strings.Split(string(routes), "\n") {
			f := strings.Fields(line)
			if len(f) < 10 || f[0] != "00000000000000000000000000000000" || f[1] != "00" || f[9] == "lo" {
				continue
			}
			flags, err := strconv.ParseUint(f[8], 16, 32)
			if err == nil && flags&1 != 0 && flags&0x200 == 0 {
				device = f[9]
				break
			}
		}
	}
	if device == "" {
		return nil
	}
	stats, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	return interfaceCounters(device, string(stats))
}

func defaultInterface(routes string) string {
	var device string
	var best uint64
	for _, line := range strings.Split(routes, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" || f[0] == "lo" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err != nil || flags&1 == 0 || flags&0x200 != 0 {
			continue
		}
		metric, err := strconv.ParseUint(f[6], 10, 32)
		if err == nil && (device == "" || metric < best) {
			device, best = f[0], metric
		}
	}
	return device
}

func interfaceCounters(device, stats string) *networkCounters {
	for _, line := range strings.Split(stats, "\n") {
		name, values, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != device {
			continue
		}
		f := strings.Fields(values)
		if len(f) < 16 {
			return nil
		}
		n := networkCounters{Interface: device}
		for i, dest := range map[int]*uint64{0: &n.RxBytes, 1: &n.RxPackets, 8: &n.TxBytes, 9: &n.TxPackets} {
			v, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				return nil
			}
			*dest = v
		}
		return &n
	}
	return nil
}
