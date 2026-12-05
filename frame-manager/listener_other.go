//go:build !linux

package main

import (
	"context"
	"net"
)

func frameListener(ctx context.Context, address, iface, _ string, device bool) (net.Listener, bool, error) {
	return regularListener(ctx, address, iface, device)
}
