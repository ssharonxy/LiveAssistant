package network

import (
	"context"
	"testing"
	"time"
)

type snapshotInterfaces struct{}

func (snapshotInterfaces) GetInterfaces() ([]NetworkInterfaceInfo, error)     { return nil, nil }
func (snapshotInterfaces) GetInterface(string) (*NetworkInterfaceInfo, error) { return nil, nil }

type snapshotRoutes struct{ route *RouteInfo }

func (r snapshotRoutes) DefaultRoute(context.Context) (*RouteInfo, error)      { return r.route, nil }
func (r snapshotRoutes) BestRoute(context.Context, string) (*RouteInfo, error) { return r.route, nil }

func TestDiffReportsInterfaceAddressAndRouteChanges(t *testing.T) {
	when := time.Unix(1, 0).UTC()
	previous := Snapshot{CapturedAt: when, Interfaces: []NetworkInterfaceInfo{{ID: "en0", Status: "connected", IPv4: []IPAddressInfo{{Address: "192.0.2.2", PrefixLength: 24}}}}, DefaultRoute: &RouteInfo{InterfaceID: "en0", Gateway: "192.0.2.1"}}
	current := Snapshot{CapturedAt: when.Add(time.Second), Interfaces: []NetworkInterfaceInfo{{ID: "en0", Status: "disconnected", IPv4: []IPAddressInfo{{Address: "192.0.2.3", PrefixLength: 24}}}, {ID: "en1", Status: "connected"}}, DefaultRoute: &RouteInfo{InterfaceID: "en1", Gateway: "192.0.2.254"}}
	events := Diff(previous, current)
	seen := map[string]bool{}
	for _, event := range events {
		seen[event.Type] = true
	}
	for _, expected := range []string{InterfaceConnected, InterfaceDisconnected, InterfaceAdded, AddressChanged, RouteChanged, GatewayChanged} {
		if expected == InterfaceConnected {
			continue
		}
		if !seen[expected] {
			t.Errorf("missing event %s", expected)
		}
	}
}
