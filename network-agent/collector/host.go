package collector

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type host struct {
	base
	path        string
	cpu         time.Duration
	at          time.Time
	idle, total uint64
	disk        rate
}

func newHost(root string) *host {
	units := map[string]string{"cpu_busy_pct": "%", "agent_cpu_pct": "%", "disk_free_bytes": "bytes", "swap_used_bytes": "bytes", "memory_used_bytes": "bytes", "disk_write_Bps": "Bps"}
	if runtime.GOOS == "darwin" {
		units["memory_pressure"] = "level"
	}
	return &host{base: base{units}, path: root}
}

var cpuIdle = regexp.MustCompile(`([0-9.]+)% idle`)
var phys = regexp.MustCompile(`PhysMem: ([0-9.]+[KMGT]?) used`)
var writes = regexp.MustCompile(`/([0-9.]+[KMGT]?) written`)
var swap = regexp.MustCompile(`used = ([0-9.]+[KMGT]?)`)

func scaled(s string) (float64, bool) {
	n, e := strconv.ParseFloat(strings.TrimRight(s, "KMGT"), 64)
	if len(s) > 0 {
		power := strings.IndexByte("KMGT", s[len(s)-1]) + 1
		for i := 0; i < power; i++ {
			n *= 1024
		}
	}
	return n, e == nil
}

func (h *host) Poll(ctx context.Context) Reading {
	v := map[string]any{}
	var st syscall.Statfs_t
	if syscall.Statfs(h.path, &st) == nil {
		v["disk_free_bytes"] = uint64(st.Bavail) * uint64(st.Bsize)
	}
	now := time.Now()
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
		t := time.Duration(u.Utime.Nano() + u.Stime.Nano())
		if !h.at.IsZero() {
			v["agent_cpu_pct"] = 100 * float64(t-h.cpu) / float64(now.Sub(h.at))
		}
		h.at, h.cpu = now, t
	}
	if runtime.GOOS == "darwin" {
		// top's first sample covers uptime. Use the second, one-second delta.
		b, e := exec.CommandContext(ctx, "/usr/bin/top", "-l", "2", "-s", "1", "-n", "0").Output()
		if e == nil {
			out := string(b)
			if i := strings.LastIndex(out, "CPU usage:"); i >= 0 {
				for k, re := range map[string]*regexp.Regexp{"cpu_busy_pct": cpuIdle, "memory_used_bytes": phys, "disk_write_Bps": writes} {
					if m := re.FindStringSubmatch(out[i:]); m != nil {
						if n, ok := scaled(m[1]); ok {
							if k == "cpu_busy_pct" {
								n = 100 - n
							}
							v[k] = n
						}
					}
				}
			}
		}
		b, _ = exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "vm.swapusage").Output()
		if m := swap.FindStringSubmatch(string(b)); m != nil {
			if n, ok := scaled(m[1]); ok {
				v["swap_used_bytes"] = n
			}
		}
		b, _ = exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "kern.memorystatus_vm_pressure_level").Output()
		if n, e := strconv.Atoi(strings.TrimSpace(string(b))); e == nil {
			v["memory_pressure"] = n
		}
	} else if runtime.GOOS == "linux" {
		h.linux(v, now)
	}
	return Reading{Status: "valid", Values: v}
}

func (h *host) linux(v map[string]any, now time.Time) {
	b, _ := os.ReadFile("/proc/stat")
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(f) >= 9 {
		var total, idle uint64
		for i, s := range f[1:9] {
			n, e := strconv.ParseUint(s, 10, 64)
			if e != nil {
				return
			}
			total += n
			if i == 3 || i == 4 {
				idle += n
			}
		}
		if h.total > 0 && total > h.total && idle >= h.idle {
			v["cpu_busy_pct"] = 100 * (1 - float64(idle-h.idle)/float64(total-h.total))
		}
		h.total, h.idle = total, idle
	}
	b, _ = os.ReadFile("/proc/meminfo")
	m := map[string]uint64{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 {
			if n, e := strconv.ParseUint(f[1], 10, 64); e == nil {
				m[f[0]] = n * 1024
			}
		}
	}
	for k, keys := range map[string][2]string{"memory_used_bytes": {"MemTotal:", "MemAvailable:"}, "swap_used_bytes": {"SwapTotal:", "SwapFree:"}} {
		a, ok := m[keys[0]]
		b, found := m[keys[1]]
		if ok && found && a >= b {
			v[k] = a - b
		}
	}
	b, _ = os.ReadFile("/proc/diskstats")
	var sectors uint64
	var key string
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		if _, err := os.Stat("/sys/block/" + f[2] + "/device"); err != nil {
			continue
		}
		n, e := strconv.ParseUint(f[9], 10, 64)
		if e == nil {
			key += f[2] + ","
			sectors += n
		}
	}
	if key != "" {
		if bps, ok := h.disk.next(now, sectors*512, key, 15*time.Second); ok {
			v["disk_write_Bps"] = bps / 8
		}
	}
}
