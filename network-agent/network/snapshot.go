package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
	"time"
)

type SnapshotManager struct {
	Interfaces InterfaceManager
	Routes     RouteManager
	Selected   func(string) bool
}

func (m SnapshotManager) Capture(ctx context.Context) (Snapshot, error) {
	items, err := m.Interfaces.GetInterfaces()
	if err != nil {
		return Snapshot{}, err
	}
	for i := range items {
		items[i].Selected = m.Selected == nil || m.Selected(items[i].ID)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	route, err := m.Routes.DefaultRoute(ctx)
	routeError := ""
	if err != nil {
		routeError = "unavailable"
	}
	for i := range items {
		items[i].IsDefault = route != nil && route.InterfaceID == items[i].ID
	}
	when := time.Now().UTC()
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s:%d:%d", runtime.GOOS, when.UnixNano(), len(items))
	for _, item := range items {
		_, _ = fmt.Fprintf(h, ":%s:%s:%s:%d", item.ID, item.Status, item.Type, item.Index)
	}
	return Snapshot{SnapshotID: "snapshot-" + hex.EncodeToString(h.Sum(nil))[:12], Platform: runtime.GOOS, CapturedAt: when, Interfaces: items, DefaultRoute: route, RouteError: routeError}, nil
}

func Diff(previous, current Snapshot) []NetworkEvent {
	old := map[string]NetworkInterfaceInfo{}
	for _, i := range previous.Interfaces {
		old[i.ID] = i
	}
	newItems := map[string]NetworkInterfaceInfo{}
	for _, i := range current.Interfaces {
		newItems[i.ID] = i
	}
	events := []NetworkEvent{}
	for id, item := range newItems {
		before, ok := old[id]
		if !ok {
			events = append(events, NetworkEvent{Type: InterfaceAdded, InterfaceID: id, Timestamp: current.CapturedAt})
			continue
		}
		if before.Status != item.Status {
			t := InterfaceConnected
			if item.Status != "connected" {
				t = InterfaceDisconnected
			}
			events = append(events, NetworkEvent{Type: t, InterfaceID: id, Timestamp: current.CapturedAt})
		}
		if fmt.Sprintf("%v/%v", before.IPv4, before.IPv6) != fmt.Sprintf("%v/%v", item.IPv4, item.IPv6) {
			events = append(events, NetworkEvent{Type: AddressChanged, InterfaceID: id, Timestamp: current.CapturedAt})
		}
	}
	for id := range old {
		if _, ok := newItems[id]; !ok {
			events = append(events, NetworkEvent{Type: InterfaceRemoved, InterfaceID: id, Timestamp: current.CapturedAt})
		}
	}
	if previous.RouteError != "" || current.RouteError != "" {
		return events
	}
	if routeKey(previous.DefaultRoute) != routeKey(current.DefaultRoute) {
		events = append(events, NetworkEvent{Type: RouteChanged, Timestamp: current.CapturedAt})
	}
	if gatewayKey(previous.DefaultRoute) != gatewayKey(current.DefaultRoute) {
		events = append(events, NetworkEvent{Type: GatewayChanged, Timestamp: current.CapturedAt})
	}
	return events
}

func routeKey(route *RouteInfo) string {
	if route == nil {
		return ""
	}
	return route.InterfaceID + "|" + route.InterfaceName
}

func gatewayKey(route *RouteInfo) string {
	if route == nil {
		return ""
	}
	return route.Gateway
}
