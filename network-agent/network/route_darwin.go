//go:build darwin

package network

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func defaultRoute(ctx context.Context, interfaces InterfaceManager) (*RouteInfo, error) {
	out, err := exec.CommandContext(ctx, "/sbin/route", "-n", "get", "default").Output()
	if err != nil {
		return nil, fmt.Errorf("read default route: %w", err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			values[strings.TrimSuffix(parts[0], ":")] = parts[1]
		}
	}
	name := values["interface"]
	r := &RouteInfo{Target: "0.0.0.0/0", Gateway: values["gateway"], InterfaceID: name, InterfaceName: name, Source: "system"}
	if name == "" {
		return nil, fmt.Errorf("default route has no interface")
	}
	return r, nil
}
