package network

import (
	"net"
	"syscall"
)

func configureDialer(d *net.Dialer, iface *NetworkInterfaceInfo, _ string) {
	d.Control = func(_, _ string, c syscall.RawConn) error {
		var inner error
		if err := c.Control(func(fd uintptr) { inner = syscall.BindToDevice(int(fd), iface.Name) }); err != nil {
			return err
		}
		return inner
	}
}
