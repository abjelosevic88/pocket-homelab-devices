// Package wol sends Wake-on-LAN magic packets.
package wol

import (
	"bytes"
	"fmt"
	"net"
	"strings"
)

// ParseMAC accepts aa:bb:cc:dd:ee:ff, aa-bb-…, aabb.ccdd.eeff or aabbccddeeff
// and returns it as aa:bb:cc:dd:ee:ff.
func ParseMAC(s string) (net.HardwareAddr, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	t = strings.NewReplacer("-", "", ":", "", ".", "").Replace(t)
	if len(t) != 12 {
		return nil, fmt.Errorf("%q is not a network card address (like a1:b2:c3:d4:e5:f6)", s)
	}
	var b strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(t[i : i+2])
	}
	hw, err := net.ParseMAC(b.String())
	if err != nil || len(hw) != 6 {
		return nil, fmt.Errorf("%q is not a network card address (like a1:b2:c3:d4:e5:f6)", s)
	}
	return hw, nil
}

// Packet is the magic packet for a MAC: six 0xFF, then the address 16 times.
func Packet(hw net.HardwareAddr) []byte {
	var b bytes.Buffer
	b.Write(bytes.Repeat([]byte{0xff}, 6))
	for i := 0; i < 16; i++ {
		b.Write(hw)
	}
	return b.Bytes()
}

// CheckAddr checks a broadcast address: an IPv4 address, optionally with a port.
func CheckAddr(addr string) error {
	if addr == "" {
		return nil
	}
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	if ip := net.ParseIP(host); ip == nil || ip.To4() == nil {
		return fmt.Errorf("the broadcast address is an IPv4 address like 192.168.1.255")
	}
	return nil
}

// Send sends the packet to addr ("" = 255.255.255.255) on ports 9 and 7, or
// once to the port addr names.
func Send(mac, addr string) error {
	hw, err := ParseMAC(mac)
	if err != nil {
		return err
	}
	if addr == "" {
		addr = "255.255.255.255"
	}
	pkt := Packet(hw)
	host, ports := addr, []string{"9", "7"}
	if h, p, err := net.SplitHostPort(addr); err == nil {
		host, ports = h, []string{p}
	}
	var last error
	sent := 0
	for _, port := range ports {
		ua, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(host, port))
		if err != nil {
			return fmt.Errorf("broadcast address: %w", err)
		}
		c, err := net.DialUDP("udp4", nil, ua)
		if err != nil {
			last = err
			continue
		}
		if _, err := c.Write(pkt); err != nil {
			last = err
		} else {
			sent++
		}
		c.Close()
	}
	if sent == 0 {
		return last
	}
	return nil
}
