//go:build darwin

package network

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// networksetup is a read-only system utility. It provides the physical-port
// mapping that net.Interfaces cannot expose on macOS.
var hardwareCache struct {
	sync.Mutex
	expires time.Time
	data    map[string]string
}

func interfaceTypeOverrides() map[string]string {
	hardwareCache.Lock()
	defer hardwareCache.Unlock()
	if time.Now().Before(hardwareCache.expires) {
		return hardwareCache.data
	}
	hardwareCache.data = readHardware()
	hardwareCache.expires = time.Now().Add(30 * time.Second)
	return hardwareCache.data
}
func readHardware() map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/usr/sbin/networksetup", "-listallhardwareports").Output()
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
