//go:build darwin

package network

import (
	"net"
	"strings"
	"syscall"
)

const (
	ipBoundIf   = 25
	ipv6BoundIf = 125
)

func configureDialer(d *net.Dialer, iface *NetworkInterfaceInfo, network string) {
	d.Control = func(_, _ string, c syscall.RawConn) error {
		var controlErr error
		err := c.Control(func(fd uintptr) {
			level, option := syscall.IPPROTO_IP, ipBoundIf
			if strings.HasSuffix(network, "6") {
				level, option = syscall.IPPROTO_IPV6, ipv6BoundIf
			}
			controlErr = syscall.SetsockoptInt(int(fd), level, option, iface.Index)
		})
		if err != nil {
			return err
		}
		return controlErr
	}
}
