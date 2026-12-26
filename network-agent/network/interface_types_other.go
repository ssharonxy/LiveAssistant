//go:build !darwin

package network

func interfaceTypeOverrides() map[string]string { return map[string]string{} }
