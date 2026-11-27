package network

import (
	"context"
	"fmt"
	"net"
	"time"
)

type NetworkAccess interface {
	DialContext(context.Context, string, string, string) (net.Conn, error)
}

type SocketManager struct{ Interfaces InterfaceManager }

func (s SocketManager) DialContext(ctx context.Context, interfaceID, network, address string) (net.Conn, error) {
	iface, err := s.Interfaces.GetInterface(interfaceID)
	if err != nil {
		return nil, err
	}
	if iface.Status != "connected" {
		return nil, fmt.Errorf("interface %q is disconnected", interfaceID)
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	configureDialer(&d, iface, network)
	return d.DialContext(ctx, network, address)
}
