package wol

import (
	"bytes"
	"net"
	"testing"
)

func TestParseMAC(t *testing.T) {
	for _, in := range []string{"A1:B2:C3:D4:E5:F6", "a1-b2-c3-d4-e5-f6", "a1b2.c3d4.e5f6", "a1b2c3d4e5f6"} {
		hw, err := ParseMAC(in)
		if err != nil || hw.String() != "a1:b2:c3:d4:e5:f6" {
			t.Errorf("%s → %v %v", in, hw, err)
		}
	}
	for _, in := range []string{"", "a1:b2", "zz:b2:c3:d4:e5:f6"} {
		if _, err := ParseMAC(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestSend(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if err := Send("a1:b2:c3:d4:e5:f6", pc.LocalAddr().String()); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 200)
	n, _, err := pc.ReadFrom(buf)
	hw, _ := ParseMAC("a1:b2:c3:d4:e5:f6")
	if err != nil || !bytes.Equal(buf[:n], Packet(hw)) || n != 102 {
		t.Fatalf("got %d bytes %v", n, err)
	}
	if CheckAddr("192.168.1.255") != nil || CheckAddr("192.168.1.255:9") != nil || CheckAddr("example.com") == nil {
		t.Error("CheckAddr")
	}
}
