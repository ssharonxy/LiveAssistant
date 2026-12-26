package network

import (
	"fmt"
	"net"
	"runtime"
	"strings"
)

type InterfaceManager interface {
	GetInterfaces() ([]NetworkInterfaceInfo, error)
	GetInterface(interfaceID string) (*NetworkInterfaceInfo, error)
}

type SystemInterfaceManager struct{}

func (SystemInterfaceManager) GetInterfaces() ([]NetworkInterfaceInfo, error) {
	return listInterfaces(true)
}

// Destination lookups only need interface addresses, not a second statistics poll.
func listInterfaces(withStats bool) ([]NetworkInterfaceInfo, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	result := make([]NetworkInterfaceInfo, 0, len(ifs))
	var typeOverrides map[string]string
	var stats map[string]NetworkInterfaceInfo
	if withStats {
		typeOverrides = interfaceTypeOverrides()
		stats = interfaceStats()
	}
	for _, iface := range ifs {
		item := NetworkInterfaceInfo{
			ID: iface.Name, Name: iface.Name, Index: iface.Index,
			Type:   classifyInterface(iface.Name, iface.Flags, typeOverrides),
			Status: interfaceStatus(iface.Flags), MTU: iface.MTU,
			MACAddress: iface.HardwareAddr.String(),
			IPv4:       []IPAddressInfo{}, IPv6: []IPAddressInfo{},
		}
		if value, ok := stats[iface.Name]; ok {
			item.CountersValid, item.TXDropped = value.CountersValid, value.TXDropped
			item.RXBytes, item.TXBytes = value.RXBytes, value.TXBytes
			item.RXPackets, item.TXPackets = value.RXPackets, value.TXPackets
			item.RXErrors, item.TXErrors = value.RXErrors, value.TXErrors
		}
		addrs, addrErr := iface.Addrs()
		if addrErr == nil {
			for _, addr := range addrs {
				ip, network, parseErr := net.ParseCIDR(addr.String())
				if parseErr != nil || ip == nil || network == nil {
					continue
				}
				entry := IPAddressInfo{Address: ip.String(), PrefixLength: prefixLength(network)}
				if ip.To4() != nil {
					item.IPv4 = append(item.IPv4, entry)
				} else {
					item.IPv6 = append(item.IPv6, entry)
				}
			}
		}
		result = append(result, item)
	}
	return result, nil
}

func (m SystemInterfaceManager) GetInterface(interfaceID string) (*NetworkInterfaceInfo, error) {
	items, err := m.GetInterfaces()
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ID == interfaceID {
			return &item, nil
		}
	}
	return nil, fmt.Errorf("network interface %q not found", interfaceID)
}

func prefixLength(n *net.IPNet) int { ones, _ := n.Mask.Size(); return ones }

func interfaceStatus(flags net.Flags) string {
	if flags&net.FlagUp == 0 || flags&net.FlagRunning == 0 {
		return "disconnected"
	}
	return "connected"
}

func classifyInterface(name string, flags net.Flags, overrides map[string]string) string {
	if flags&net.FlagLoopback != 0 || name == "lo0" || name == "lo" {
		return InterfaceLoopback
	}
	if value, ok := overrides[name]; ok {
		return value
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "utun") || strings.HasPrefix(lower, "tun") || strings.HasPrefix(lower, "tap") {
		return InterfaceTunnel
	}
	if strings.HasPrefix(lower, "bridge") || strings.HasPrefix(lower, "docker") || strings.HasPrefix(lower, "veth") || strings.HasPrefix(lower, "vmnet") || strings.HasPrefix(lower, "virbr") {
		return InterfaceVirtual
	}
	if runtime.GOOS == "darwin" {
		if strings.HasPrefix(lower, "en") {
			if lower == "en0" || strings.Contains(lower, "wifi") {
				return InterfaceWiFi
			}
			return InterfaceEthernet
		}
	}
	if strings.HasPrefix(lower, "wl") || strings.HasPrefix(lower, "wlan") || strings.HasPrefix(lower, "wifi") {
		return InterfaceWiFi
	}
	if strings.HasPrefix(lower, "usb") || strings.Contains(lower, "usb") {
		return InterfaceUSB
	}
	if flags&net.FlagBroadcast != 0 {
		return InterfaceEthernet
	}
	return InterfaceUnknown
}
