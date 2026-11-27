//go:build !darwin

package network

import (
	"context"
	"fmt"
	"net"
)

func defaultRoute(ctx context.Context, interfaces InterfaceManager) (*RouteInfo, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", "1.1.1.1:9")
	if err != nil {
		return nil, fmt.Errorf("resolve default route: %w", err)
	}
	defer conn.Close()
	local := conn.LocalAddr().(*net.UDPAddr)
	items, _ := interfaces.GetInterfaces()
	for _, iface := range items {
		for _, a := range append(iface.IPv4, iface.IPv6...) {
			if a.Address == local.IP.String() {
				return &RouteInfo{Target: "0.0.0.0/0", InterfaceID: iface.ID, InterfaceName: iface.Name, Source: local.IP.String()}, nil
			}
		}
	}
	return &RouteInfo{Target: "0.0.0.0/0", Source: local.IP.String()}, nil
}
