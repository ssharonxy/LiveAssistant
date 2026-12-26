//go:build !darwin && !linux

package network

func interfaceStats() map[string]NetworkInterfaceInfo { return map[string]NetworkInterfaceInfo{} }
