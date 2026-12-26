package network

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func interfaceStats() map[string]NetworkInterfaceInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/netstat", "-ibn").Output()
	if err != nil {
		return nil
	}
	return parseStats(string(out))
}

// A link without a hardware address has no Address column in netstat.
func parseStats(out string) map[string]NetworkInterfaceInfo {
	result := make(map[string]NetworkInterfaceInfo)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || !strings.HasPrefix(f[2], "<Link#") {
			continue
		}
		start := 3
		if strings.Contains(f[3], ":") {
			start++
		}
		var v [6]uint64
		good := true
		for i := range v {
			n, err := strconv.ParseUint(f[start+i], 10, 64)
			if err != nil {
				good = false
				break
			}
			v[i] = n
		}
		if good {
			result[strings.TrimSuffix(f[0], "*")] = NetworkInterfaceInfo{CountersValid: true, RXPackets: v[0], RXErrors: v[1], RXBytes: v[2], TXPackets: v[3], TXErrors: v[4], TXBytes: v[5]}
		}
	}
	return result
}
