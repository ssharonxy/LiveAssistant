//go:build !darwin

package network

import "net"

func configureDialer(_ *net.Dialer, _ *NetworkInterfaceInfo, _ string) {}
