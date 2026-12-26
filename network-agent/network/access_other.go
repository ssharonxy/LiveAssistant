//go:build !darwin && !linux

package network

import (
	"errors"
	"net"
	"syscall"
)

func configureDialer(d *net.Dialer, _ *NetworkInterfaceInfo, _ string) {
	d.Control = func(string, string, syscall.RawConn) error { return errors.New("interface binding unsupported") }
}
