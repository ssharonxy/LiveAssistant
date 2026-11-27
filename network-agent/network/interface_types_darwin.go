//go:build darwin

package network

import (
	"os/exec"
	"strings"
)

// networksetup is a read-only system utility. It provides the physical-port
// mapping that net.Interfaces cannot expose on macOS.
func interfaceTypeOverrides() map[string]string {
	output, err := exec.Command("/usr/sbin/networksetup", "-listallhardwareports").Output()
	if err != nil {
		return map[string]string{}
	}
	result := map[string]string{}
	port := ""
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Hardware Port:") {
			port = strings.TrimSpace(strings.TrimPrefix(line, "Hardware Port:"))
			continue
		}
		if !strings.HasPrefix(line, "Device:") {
			continue
		}
		device := strings.TrimSpace(strings.TrimPrefix(line, "Device:"))
		lower := strings.ToLower(port)
		switch {
		case strings.Contains(lower, "wi-fi"), strings.Contains(lower, "wifi"):
			result[device] = InterfaceWiFi
		case strings.Contains(lower, "usb"):
			result[device] = InterfaceUSB
		case strings.Contains(lower, "ethernet"), strings.Contains(lower, "thunderbolt"), strings.Contains(lower, "built-in"):
			result[device] = InterfaceEthernet
		}
	}
	return result
}
