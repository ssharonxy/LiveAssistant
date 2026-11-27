//go:build !darwin

package network

func interfaceStats() map[string]NetworkInterfaceInfo { return map[string]NetworkInterfaceInfo{} }
