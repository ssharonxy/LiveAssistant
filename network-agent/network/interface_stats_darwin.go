//go:build darwin

package network

import (
	"os/exec"
	"strconv"
	"strings"
)

func interfaceStats() map[string]NetworkInterfaceInfo {
	result := map[string]NetworkInterfaceInfo{}
	output, err := exec.Command("/usr/sbin/netstat", "-ib").Output()
	if err != nil {
		return result
	}
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || !strings.HasPrefix(fields[2], "<Link#") {
			continue
		}
		values := make([]uint64, 6)
		valid := true
		for i, index := range []int{4, 5, 6, 7, 8, 9} {
			value, parseErr := strconv.ParseUint(fields[index], 10, 64)
			if parseErr != nil {
				valid = false
				break
			}
			values[i] = value
		}
		if valid {
			result[fields[0]] = NetworkInterfaceInfo{RXPackets: values[0], RXErrors: values[1], RXBytes: values[2], TXPackets: values[3], TXErrors: values[4], TXBytes: values[5]}
		}
	}
	return result
}
