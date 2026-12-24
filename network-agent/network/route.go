package network

import (
	"context"
	"fmt"
	"net"
	"time"
)

type RouteManager interface {
	DefaultRoute(context.Context) (*RouteInfo, error)
	BestRoute(context.Context, string) (*RouteInfo, error)
}

type SystemRouteManager struct{ Interfaces InterfaceManager }

func (m SystemRouteManager) BestRoute(ctx context.Context, target string) (*RouteInfo, error) {
	ip := net.ParseIP(target)
	if ip == nil {
		return nil, fmt.Errorf("invalid target IP %q", target)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	// UDP connect asks the kernel for the route without sending a packet.
	conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "udp", net.JoinHostPort(target, "9"))
	if err != nil {
		return nil, fmt.Errorf("resolve route to %s: %w", target, err)
	}
	defer conn.Close()
	local := conn.LocalAddr().(*net.UDPAddr)
	var items []NetworkInterfaceInfo
	if _, system := m.Interfaces.(SystemInterfaceManager); system {
		items, err = listInterfaces(false)
	} else {
		items, err = m.Interfaces.GetInterfaces()
	}
	if err != nil {
		return nil, err
	}
	result := &RouteInfo{Target: target, Source: local.IP.String()}
	for _, iface := range items {
		for _, addr := range append(iface.IPv4, iface.IPv6...) {
			if addr.Address == local.IP.String() {
				if result.InterfaceID != "" && result.InterfaceID != iface.ID {
					return nil, fmt.Errorf("ambiguous route interface")
				}
				result.InterfaceID, result.InterfaceName = iface.ID, iface.Name
			}
		}
	}
	return result, nil
}

func (m SystemRouteManager) DefaultRoute(ctx context.Context) (*RouteInfo, error) {
	return defaultRoute(ctx, m.Interfaces)
}
