package network

import (
	"os"
	"strconv"
	"strings"
)

func interfaceStats() map[string]NetworkInterfaceInfo {
	out, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	stats := map[string]NetworkInterfaceInfo{}
	for _, line := range strings.Split(string(out), "\n") {
		name, tail, ok := strings.Cut(line, ":")
		f := strings.Fields(tail)
		if !ok || len(f) < 16 {
			continue
		}
		var v [16]uint64
		for i := range v {
			v[i], err = strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				break
			}
		}
		if err == nil {
			stats[strings.TrimSpace(name)] = NetworkInterfaceInfo{CountersValid: true, RXBytes: v[0], RXPackets: v[1], RXErrors: v[2], TXBytes: v[8], TXPackets: v[9], TXErrors: v[10], TXDropped: &v[11]}
		}
	}
	return stats
}
