package main

import (
	"fmt"
	"net"
	"net/netip"
)

// Check the selected address at startup. Tunnel configuration and keys stay with the OS.
func checkTunnelBind(name, host string, allowRemote bool) error {
	if name == "" {
		return nil
	}
	if !allowRemote {
		return fmt.Errorf("--tunnel-interface requires --allow-non-loopback")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Unmap().IsGlobalUnicast() || ip.Zone() != "" {
		return fmt.Errorf("--tunnel-interface requires --addr with a specific non-loopback IP")
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return fmt.Errorf("cannot find tunnel interface %q: %w", name, err)
	}
	if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return fmt.Errorf("tunnel interface %q is down or loopback", name)
	}
	addresses, err := iface.Addrs()
	if err != nil {
		return fmt.Errorf("cannot read tunnel addresses for %q: %w", name, err)
	}
	if !interfaceOwnsAddress(addresses, ip) {
		return fmt.Errorf("--addr IP %s is not assigned to tunnel interface %q", host, name)
	}
	return nil
}

func interfaceOwnsAddress(addresses []net.Addr, target netip.Addr) bool {
	for _, address := range addresses {
		switch a := address.(type) {
		case *net.IPNet:
			if ip, ok := netip.AddrFromSlice(a.IP); ok && ip.Unmap() == target.Unmap() {
				return true
			}
		case *net.IPAddr:
			if ip, ok := netip.AddrFromSlice(a.IP); ok && ip.Unmap() == target.Unmap() {
				return true
			}
		}
	}
	return false
}
