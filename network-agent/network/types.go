package network

import "time"

const (
	InterfaceEthernet = "ethernet"
	InterfaceWiFi     = "wifi"
	InterfaceUSB      = "usb_ethernet"
	InterfaceLoopback = "loopback"
	InterfaceVirtual  = "virtual"
	InterfaceTunnel   = "tunnel"
	InterfaceUnknown  = "unknown"
)

const (
	InterfaceAdded        = "interface_added"
	InterfaceRemoved      = "interface_removed"
	InterfaceConnected    = "interface_connected"
	InterfaceDisconnected = "interface_disconnected"
	AddressChanged        = "address_changed"
	GatewayChanged        = "gateway_changed"
	RouteChanged          = "route_changed"
)

type IPAddressInfo struct {
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix_length"`
}

type NetworkInterfaceInfo struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Index         int             `json:"index"`
	Type          string          `json:"type"`
	Status        string          `json:"status"`
	MACAddress    string          `json:"mac_address,omitempty"`
	IPv4          []IPAddressInfo `json:"ipv4"`
	IPv6          []IPAddressInfo `json:"ipv6"`
	MTU           int             `json:"mtu"`
	IsDefault     bool            `json:"is_default"`
	Selected      bool            `json:"selected"`
	CountersValid bool            `json:"counters_valid"`
	TXDropped     *uint64         `json:"tx_dropped,omitempty"`
	RXBytes       uint64          `json:"rx_bytes,omitempty"`
	TXBytes       uint64          `json:"tx_bytes,omitempty"`
	RXPackets     uint64          `json:"rx_packets,omitempty"`
	TXPackets     uint64          `json:"tx_packets,omitempty"`
	RXErrors      uint64          `json:"rx_errors,omitempty"`
	TXErrors      uint64          `json:"tx_errors,omitempty"`
}

type Snapshot struct {
	SnapshotID   string                 `json:"snapshot_id"`
	Platform     string                 `json:"platform"`
	CapturedAt   time.Time              `json:"captured_at"`
	Interfaces   []NetworkInterfaceInfo `json:"interfaces"`
	RouteError   string                 `json:"route_error,omitempty"`
	DefaultRoute *RouteInfo             `json:"default_route,omitempty"`
}

type RouteInfo struct {
	Target        string `json:"target"`
	Gateway       string `json:"gateway,omitempty"`
	InterfaceID   string `json:"interface_id,omitempty"`
	InterfaceName string `json:"interface_name,omitempty"`
	Source        string `json:"source,omitempty"`
}

type NetworkEvent struct {
	Type        string    `json:"event_type"`
	InterfaceID string    `json:"interface_id,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
	Details     string    `json:"details,omitempty"`
}
