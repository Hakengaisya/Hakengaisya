package main

import (
	"net"
	"net/netip"
	"testing"
)

func TestOptionalTunnelBind(t *testing.T) {
	if err := checkTunnelBind("", "127.0.0.1", false); err != nil {
		t.Fatal(err)
	}
	if checkTunnelBind("fixture", "10.5.4.3", false) == nil {
		t.Fatal("cannot opt into remote access with just an interface name")
	}
	for _, host := range []string{"", "0.0.0.0", "::", "::1", "127.0.0.1", "::ffff:127.0.0.1", "localhost", "224.0.0.1", "10.5.4.3"} {
		if checkTunnelBind("missing-fixture-interface-62af913", host, true) == nil {
			t.Fatalf("unexpected fallback for %q", host)
		}
	}
	addresses := []net.Addr{
		&net.IPNet{IP: net.ParseIP("10.5.4.3"), Mask: net.CIDRMask(24, 32)},
		&net.IPAddr{IP: net.ParseIP("fd02::4")},
	}
	for host, want := range map[string]bool{"10.5.4.3": true, "10.5.4.4": false, "fd02::4": true, "fd02::5": false} {
		if interfaceOwnsAddress(addresses, netip.MustParseAddr(host)) != want {
			t.Fatalf("incorrect interface match for %s", host)
		}
	}
}
