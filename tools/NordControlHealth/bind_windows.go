package main

import (
	"fmt"
	"net"
	"syscall"
)

// Check for conflicts without ever putting the socket into the listening state.
// SO_EXCLUSIVEADDRUSE matches Go's Windows TCP listener ownership semantics.
func checkIndicatorAddress(address string) error {
	a, err := net.ResolveTCPAddr("tcp", address)
	if err != nil {
		return fmt.Errorf("invalid indicator address: %w", err)
	}
	var data syscall.WSAData
	if err = syscall.WSAStartup(0x202, &data); err != nil {
		return err
	}
	defer syscall.WSACleanup()
	family := syscall.AF_INET6
	var sa syscall.Sockaddr
	if ip := a.IP.To4(); ip != nil {
		family = syscall.AF_INET
		v := &syscall.SockaddrInet4{Port: a.Port}
		copy(v.Addr[:], ip)
		sa = v
	} else {
		v := &syscall.SockaddrInet6{Port: a.Port}
		copy(v.Addr[:], a.IP.To16())
		if a.Zone != "" {
			iface, e := net.InterfaceByName(a.Zone)
			if e != nil {
				return e
			}
			v.ZoneId = uint32(iface.Index)
		}
		sa = v
	}
	s, err := syscall.Socket(family, syscall.SOCK_STREAM, syscall.IPPROTO_TCP)
	if err != nil {
		return err
	}
	defer syscall.Closesocket(s)
	if err = syscall.SetsockoptInt(s, syscall.SOL_SOCKET, -5, 1); err != nil {
		return err
	}
	if err = syscall.Bind(s, sa); err != nil {
		return fmt.Errorf("cannot bind indicator %s (check whether the port is occupied): %w", address, err)
	}
	return nil
}
