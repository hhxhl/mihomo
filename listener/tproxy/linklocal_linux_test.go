//go:build linux

package tproxy

import (
	"net"
	"net/netip"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func TestLinkLocalOriginalDestination(t *testing.T) {
	// Recreate the native IPV6_ORIGDSTADDR cmsg, including sin6_scope_id.
	buf := make([]byte, unix.CmsgSpace(unix.SizeofSockaddrInet6))
	header := (*unix.Cmsghdr)(unsafe.Pointer(&buf[0]))
	header.Level, header.Type = unix.SOL_IPV6, unix.IPV6_ORIGDSTADDR
	header.SetLen(unix.CmsgLen(unix.SizeofSockaddrInet6))
	data := buf[unix.CmsgLen(0):]
	raw := (*unix.RawSockaddrInet6)(unsafe.Pointer(&data[0]))
	raw.Family, raw.Scope_id = unix.AF_INET6, 47
	raw.Addr = netip.MustParseAddr("fe80::1").As16()
	data[2], data[3] = 0, 53
	got, err := getOrigDst(buf)
	if err != nil || got != netip.MustParseAddrPort("[fe80::1%47]:53") {
		t.Fatalf("original destination: %v %v", got, err)
	}
	raw.Addr = netip.MustParseAddr("2001:db8::1").As16()
	got, err = getOrigDst(buf)
	if err != nil || got != netip.MustParseAddrPort("[2001:db8::1]:53") {
		t.Fatalf("global address must not gain a zone: %v %v", got, err)
	}
}

func TestLinkLocalReplySource(t *testing.T) {
	ap := netip.MustParseAddrPort
	p := packet{origDst: ap("[fe80::1%47]:53"), lAddr: ap("[fe80::abcd%lo]:11111")}
	if got := p.replySource(ap("[fe80::1]:53")); got != p.origDst {
		t.Fatal(got)
	}
	for _, input := range []string{"[fe80::2]:53", "[fe80::1]:123", "[fe80::1%9]:53", "[2001:db8::1]:53", "192.0.2.1:53"} {
		if got := p.replySource(ap(input)); got != ap(input) {
			t.Fatalf("changed %s to %s", input, got)
		}
	}
	p.origDst = ap("[fe80::1]:53")
	if got := p.replySource(p.origDst); got != ap("[fe80::1%lo]:53") {
		t.Fatal(got)
	}
}

func TestUnscopedSocketAddresses(t *testing.T) {
	for _, input := range []string{"192.0.2.1:53", "[2001:db8::1]:53"} {
		addr := netip.MustParseAddrPort(input)
		sa, err := udpAddrToSockAddr(addr)
		if err != nil {
			t.Fatal(err)
		}
		if addr.Addr().Is4() {
			if got := sa.(*syscall.SockaddrInet4); got.Addr != addr.Addr().As4() || got.Port != 53 {
				t.Fatal(got)
			}
		} else if got := sa.(*syscall.SockaddrInet6); got.Addr != addr.Addr().As16() || got.Port != 53 || got.ZoneId != 0 {
			t.Fatal(got)
		}
	}
}

func TestLinkLocalSocketZone(t *testing.T) {
	iface, err := net.InterfaceByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]uint32{"lo": uint32(iface.Index), "47": 47} {
		sa, err := udpAddrToSockAddr(netip.MustParseAddrPort("[fe80::1%"+name+"]:53"))
		if err != nil || sa.(*syscall.SockaddrInet6).ZoneId != want {
			t.Fatalf("zone %s: %v %v", name, sa, err)
		}
	}
	if _, err := udpAddrToSockAddr(netip.MustParseAddrPort("[fe80::1]:53")); err == nil {
		t.Fatal("accepted missing scope")
	}
}
