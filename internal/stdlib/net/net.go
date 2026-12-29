package net

import (
	"go/ast"
	"go/constant"
	"net"
	"net/netip"
	"os"
	"strings"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/inputlog"

	"github.com/podhmo/minigo/internal/stdlib"

	"github.com/podhmo/minigo/internal/runtime"
)

// Install binds net wholesale: sockets, DNS and syscall plumbing
// cannot be interpreted. Interfaces stay typedefs; concrete values are
// GoValue boxes dispatching through reflection.
func Install(bind stdlib.Bind, h stdlib.Helpers, unwrapFile func(any) *os.File) {
	// net: sockets, DNS and syscall plumbing cannot be interpreted, so
	// the package is bound wholesale. The interfaces stay typedefs so
	// script code declares net.Conn/net.Listener/net.Addr/net.Error;
	// concrete values arrive as GoValue boxes whose methods dispatch
	// through reflection, and script pointers (e.g. &net.TCPAddr{...})
	// unbox via hostbridge.GoNative at call boundaries.
	tbl := map[string]runtime.Value{
		"Addr":                stdlib.InterfaceType[net.Addr]("net.Addr"),
		"Conn":                stdlib.InterfaceType[net.Conn]("net.Conn"),
		"Listener":            stdlib.InterfaceType[net.Listener]("net.Listener"),
		"PacketConn":          stdlib.InterfaceType[net.PacketConn]("net.PacketConn"),
		"Error":               stdlib.InterfaceType[net.Error]("net.Error"),
		"Buffers":             stdlib.HostType("net.Buffers", func() any { return net.Buffers(nil) }),
		"Dialer":              stdlib.HostType("net.Dialer", func() any { return &net.Dialer{} }),
		"ListenConfig":        stdlib.HostType("net.ListenConfig", func() any { return &net.ListenConfig{} }),
		"Resolver":            stdlib.HostType("net.Resolver", func() any { return &net.Resolver{} }),
		"Interface":           stdlib.HostType("net.Interface", func() any { return net.Interface{} }),
		"HardwareAddr":        stdlib.HostType("net.HardwareAddr", func() any { return net.HardwareAddr{} }),
		"IPv4len":             &runtime.UConst{V: constant.MakeInt64(net.IPv4len)},
		"IPv6len":             &runtime.UConst{V: constant.MakeInt64(net.IPv6len)},
		"Flags":               stdlib.HostType("net.Flags", func() any { return net.Flags(0) }),
		"FlagUp":              &runtime.GoValue{V: net.FlagUp},
		"FlagBroadcast":       &runtime.GoValue{V: net.FlagBroadcast},
		"FlagLoopback":        &runtime.GoValue{V: net.FlagLoopback},
		"FlagPointToPoint":    &runtime.GoValue{V: net.FlagPointToPoint},
		"FlagMulticast":       &runtime.GoValue{V: net.FlagMulticast},
		"FlagRunning":         &runtime.GoValue{V: net.FlagRunning},
		"IP":                  stdlib.HostType("net.IP", func() any { return net.IP{} }),
		"IPMask":              stdlib.HostType("net.IPMask", func() any { return net.IPMask{} }),
		"IPAddr":              stdlib.HostType("net.IPAddr", func() any { return &net.IPAddr{} }),
		"IPNet":               stdlib.HostType("net.IPNet", func() any { return &net.IPNet{} }),
		"TCPAddr":             stdlib.HostType("net.TCPAddr", func() any { return &net.TCPAddr{} }),
		"TCPConn":             stdlib.HostType("net.TCPConn", func() any { return &net.TCPConn{} }),
		"TCPListener":         stdlib.HostType("net.TCPListener", func() any { return &net.TCPListener{} }),
		"UDPAddr":             stdlib.HostType("net.UDPAddr", func() any { return &net.UDPAddr{} }),
		"UDPConn":             stdlib.HostType("net.UDPConn", func() any { return &net.UDPConn{} }),
		"UnixAddr":            stdlib.HostType("net.UnixAddr", func() any { return &net.UnixAddr{} }),
		"UnixConn":            stdlib.HostType("net.UnixConn", func() any { return &net.UnixConn{} }),
		"UnixListener":        stdlib.HostType("net.UnixListener", func() any { return &net.UnixListener{} }),
		"OpError":             stdlib.HostType("net.OpError", func() any { return &net.OpError{} }),
		"DNSConfigError":      stdlib.HostType("net.DNSConfigError", func() any { return &net.DNSConfigError{} }),
		"KeepAliveConfig":     stdlib.HostType("net.KeepAliveConfig", func() any { return &net.KeepAliveConfig{} }),
		"IPConn":              stdlib.HostType("net.IPConn", func() any { return &net.IPConn{} }),
		"MX":                  stdlib.HostType("net.MX", func() any { return &net.MX{} }),
		"NS":                  stdlib.HostType("net.NS", func() any { return &net.NS{} }),
		"SRV":                 stdlib.HostType("net.SRV", func() any { return &net.SRV{} }),
		"UnknownNetworkError": hostString("UnknownNetworkError", net.UnknownNetworkError("")),
		"DNSError":            stdlib.HostType("net.DNSError", func() any { return &net.DNSError{} }),
		"AddrError":           stdlib.HostType("net.AddrError", func() any { return &net.AddrError{} }),
		"ParseError":          stdlib.HostType("net.ParseError", func() any { return &net.ParseError{} }),
		"InvalidAddrError":    hostString("InvalidAddrError", net.InvalidAddrError("")),
		"Dial":                h.Fn("net.Dial", func(a []any) (any, error) { return stdlib.RetErr2(net.Dial(stdlib.Str(a[0]), stdlib.Str(a[1]))) }, net.Dial),
		"DialIP": h.Fn("net.DialIP", func(a []any) (any, error) {
			return stdlib.RetErr2(net.DialIP(stdlib.Str(a[0]), ipAddrOf(a[1]), ipAddrOf(a[2])))
		}, net.DialIP),
		"DialTCP": h.Fn("net.DialTCP", func(a []any) (any, error) {
			return stdlib.RetErr2(net.DialTCP(stdlib.Str(a[0]), tcpAddrOf(a[1]), tcpAddrOf(a[2])))
		}, net.DialTCP),
		"DialTimeout": h.Fn("net.DialTimeout", func(a []any) (any, error) {
			return stdlib.RetErr2(net.DialTimeout(stdlib.Str(a[0]), stdlib.Str(a[1]), stdlib.DurOf(a[2])))
		}, net.DialTimeout),
		"DialUDP": h.Fn("net.DialUDP", func(a []any) (any, error) {
			return stdlib.RetErr2(net.DialUDP(stdlib.Str(a[0]), udpAddrOf(a[1]), udpAddrOf(a[2])))
		}, net.DialUDP),
		"DialUnix": h.Fn("net.DialUnix", func(a []any) (any, error) {
			return stdlib.RetErr2(net.DialUnix(stdlib.Str(a[0]), unixAddrOf(a[1]), unixAddrOf(a[2])))
		}, net.DialUnix),
		"Listen":   h.Fn("net.Listen", func(a []any) (any, error) { return stdlib.RetErr2(net.Listen(stdlib.Str(a[0]), stdlib.Str(a[1]))) }, net.Listen),
		"ListenIP": h.Fn("net.ListenIP", func(a []any) (any, error) { return stdlib.RetErr2(net.ListenIP(stdlib.Str(a[0]), ipAddrOf(a[1]))) }, net.ListenIP),
		"ListenPacket": h.Fn("net.ListenPacket", func(a []any) (any, error) {
			return stdlib.RetErr2(net.ListenPacket(stdlib.Str(a[0]), stdlib.Str(a[1])))
		}, net.ListenPacket),
		"ListenTCP":  h.Fn("net.ListenTCP", func(a []any) (any, error) { return stdlib.RetErr2(net.ListenTCP(stdlib.Str(a[0]), tcpAddrOf(a[1]))) }, net.ListenTCP),
		"ListenUDP":  h.Fn("net.ListenUDP", func(a []any) (any, error) { return stdlib.RetErr2(net.ListenUDP(stdlib.Str(a[0]), udpAddrOf(a[1]))) }, net.ListenUDP),
		"ListenUnix": h.Fn("net.ListenUnix", func(a []any) (any, error) { return stdlib.RetErr2(net.ListenUnix(stdlib.Str(a[0]), unixAddrOf(a[1]))) }, net.ListenUnix),
		"ListenMulticastUDP": h.Fn("net.ListenMulticastUDP", func(a []any) (any, error) {
			return stdlib.RetErr2(net.ListenMulticastUDP(stdlib.Str(a[0]), netIfaceOf(a[1]), udpAddrOf(a[2])))
		}, net.ListenMulticastUDP),
		"FileConn":       h.Fn("net.FileConn", func(a []any) (any, error) { return stdlib.RetErr2(net.FileConn(netFileOf(unwrapFile, a[0]))) }, net.FileConn),
		"FileListener":   h.Fn("net.FileListener", func(a []any) (any, error) { return stdlib.RetErr2(net.FileListener(netFileOf(unwrapFile, a[0]))) }, net.FileListener),
		"FilePacketConn": h.Fn("net.FilePacketConn", func(a []any) (any, error) { return stdlib.RetErr2(net.FilePacketConn(netFileOf(unwrapFile, a[0]))) }, net.FilePacketConn),
		"Pipe": h.Fn("net.Pipe", func(a []any) (any, error) {
			c1, c2 := net.Pipe()
			return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(c1), stdlib.ScriptVal(c2)}}, nil
		}, net.Pipe),
		"ResolveTCPAddr": h.Fn("net.ResolveTCPAddr", func(a []any) (any, error) {
			return stdlib.RetErr2(net.ResolveTCPAddr(stdlib.Str(a[0]), stdlib.Str(a[1])))
		}, net.ResolveTCPAddr),
		"ResolveUDPAddr": h.Fn("net.ResolveUDPAddr", func(a []any) (any, error) {
			return stdlib.RetErr2(net.ResolveUDPAddr(stdlib.Str(a[0]), stdlib.Str(a[1])))
		}, net.ResolveUDPAddr),
		"ResolveIPAddr": h.Fn("net.ResolveIPAddr", func(a []any) (any, error) {
			return stdlib.RetErr2(net.ResolveIPAddr(stdlib.Str(a[0]), stdlib.Str(a[1])))
		}, net.ResolveIPAddr),
		"ResolveUnixAddr": h.Fn("net.ResolveUnixAddr", func(a []any) (any, error) {
			return stdlib.RetErr2(net.ResolveUnixAddr(stdlib.Str(a[0]), stdlib.Str(a[1])))
		}, net.ResolveUnixAddr),
		"TCPAddrFromAddrPort": h.Fn("net.TCPAddrFromAddrPort", func(a []any) (any, error) { return net.TCPAddrFromAddrPort(addrPortOf(a[0])), nil }, net.TCPAddrFromAddrPort),
		"UDPAddrFromAddrPort": h.Fn("net.UDPAddrFromAddrPort", func(a []any) (any, error) { return net.UDPAddrFromAddrPort(addrPortOf(a[0])), nil }, net.UDPAddrFromAddrPort),
		"SplitHostPort": h.Fn("net.SplitHostPort", func(a []any) (any, error) {
			h, p, err := net.SplitHostPort(stdlib.Str(a[0]))
			return &runtime.Tuple{Elems: []runtime.Value{h, p, stdlib.ErrVal(err)}}, nil
		}, net.SplitHostPort),
		"JoinHostPort": h.Fn("net.JoinHostPort", func(a []any) (any, error) { return net.JoinHostPort(stdlib.Str(a[0]), stdlib.Str(a[1])), nil }, net.JoinHostPort),
		"ParseIP":      h.Fn("net.ParseIP", func(a []any) (any, error) { return net.ParseIP(stdlib.Str(a[0])), nil }, net.ParseIP),
		"ParseCIDR": h.Fn("net.ParseCIDR", func(a []any) (any, error) {
			ip, ipn, err := net.ParseCIDR(stdlib.Str(a[0]))
			return &runtime.Tuple{Elems: []runtime.Value{stdlib.ScriptVal(ip), stdlib.ScriptVal(ipn), stdlib.ErrVal(err)}}, nil
		}, net.ParseCIDR),
		"ParseMAC": h.Fn("net.ParseMAC", func(a []any) (any, error) { return stdlib.RetErr2(net.ParseMAC(stdlib.Str(a[0]))) }, net.ParseMAC),
		"IPv4": h.Fn("net.IPv4", func(a []any) (any, error) {
			return net.IPv4(byte(stdlib.IntOf(a[0])), byte(stdlib.IntOf(a[1])), byte(stdlib.IntOf(a[2])), byte(stdlib.IntOf(a[3]))), nil
		}, net.IPv4),
		"IPv4Mask": h.Fn("net.IPv4Mask", func(a []any) (any, error) {
			return net.IPv4Mask(byte(stdlib.IntOf(a[0])), byte(stdlib.IntOf(a[1])), byte(stdlib.IntOf(a[2])), byte(stdlib.IntOf(a[3]))), nil
		}, net.IPv4Mask),
		"CIDRMask":    h.Fn("net.CIDRMask", func(a []any) (any, error) { return net.CIDRMask(stdlib.IntOf(a[0]), stdlib.IntOf(a[1])), nil }, net.CIDRMask),
		"LookupAddr":  h.Fn("net.LookupAddr", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupAddr(stdlib.Str(a[0]))) }, net.LookupAddr),
		"LookupCNAME": h.Fn("net.LookupCNAME", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupCNAME(stdlib.Str(a[0]))) }, net.LookupCNAME),
		"LookupHost":  h.Fn("net.LookupHost", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupHost(stdlib.Str(a[0]))) }, net.LookupHost),
		"LookupIP":    h.Fn("net.LookupIP", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupIP(stdlib.Str(a[0]))) }, net.LookupIP),
		"LookupMX":    h.Fn("net.LookupMX", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupMX(stdlib.Str(a[0]))) }, net.LookupMX),
		"LookupNS":    h.Fn("net.LookupNS", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupNS(stdlib.Str(a[0]))) }, net.LookupNS),
		"LookupPort":  h.Fn("net.LookupPort", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupPort(stdlib.Str(a[0]), stdlib.Str(a[1]))) }, net.LookupPort),
		"LookupSRV": h.Fn("net.LookupSRV", func(a []any) (any, error) {
			cname, srvs, err := net.LookupSRV(stdlib.Str(a[0]), stdlib.Str(a[1]), stdlib.Str(a[2]))
			return &runtime.Tuple{Elems: []runtime.Value{cname, stdlib.ScriptVal(srvs), stdlib.ErrVal(err)}}, nil
		}, net.LookupSRV),
		"LookupTXT":                  h.Fn("net.LookupTXT", func(a []any) (any, error) { return stdlib.RetErr2(net.LookupTXT(stdlib.Str(a[0]))) }, net.LookupTXT),
		"Interfaces":                 h.Fn("net.Interfaces", func(a []any) (any, error) { return stdlib.RetErr2(net.Interfaces()) }, net.Interfaces),
		"InterfaceAddrs":             h.Fn("net.InterfaceAddrs", func(a []any) (any, error) { return stdlib.RetErr2(net.InterfaceAddrs()) }, net.InterfaceAddrs),
		"InterfaceByIndex":           h.Fn("net.InterfaceByIndex", func(a []any) (any, error) { return stdlib.RetErr2(net.InterfaceByIndex(stdlib.IntOf(a[0]))) }, net.InterfaceByIndex),
		"InterfaceByName":            h.Fn("net.InterfaceByName", func(a []any) (any, error) { return stdlib.RetErr2(net.InterfaceByName(stdlib.Str(a[0]))) }, net.InterfaceByName),
		"DefaultResolver":            &runtime.GoValue{V: net.DefaultResolver},
		"ErrClosed":                  &runtime.GoValue{V: net.ErrClosed},
		"ErrWriteToConnected":        &runtime.GoValue{V: net.ErrWriteToConnected},
		"IPv4zero":                   &runtime.GoValue{V: net.IPv4zero},
		"IPv4bcast":                  &runtime.GoValue{V: net.IPv4bcast},
		"IPv4allsys":                 &runtime.GoValue{V: net.IPv4allsys},
		"IPv4allrouter":              &runtime.GoValue{V: net.IPv4allrouter},
		"IPv6zero":                   &runtime.GoValue{V: net.IPv6zero},
		"IPv6unspecified":            &runtime.GoValue{V: net.IPv6unspecified},
		"IPv6interfacelocalallnodes": &runtime.GoValue{V: net.IPv6interfacelocalallnodes},
		"IPv6linklocalallnodes":      &runtime.GoValue{V: net.IPv6linklocalallnodes},
		"IPv6linklocalallrouters":    &runtime.GoValue{V: net.IPv6linklocalallrouters},
		"IPv6loopback":               &runtime.GoValue{V: net.IPv6loopback},
	}
	for name, v := range tbl {
		if fn, ok := v.(*runtime.BuiltinFunc); ok {
			logInputs(name, fn)
		}
	}
	bind("net", tbl)
}

// logInputs makes a function that asks something outside the process say so.
// Listening does not.
func logInputs(name string, fn *runtime.BuiltinFunc) {
	call := fn.Fn
	switch {
	case strings.HasPrefix(name, "Dial"):
		fn.Fn = func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			inputlog.Dial("net."+name, dialAddr(args))
			return call(vm, args)
		}
	case strings.HasPrefix(name, "Lookup"), strings.HasPrefix(name, "Interface"), strings.HasPrefix(name, "Resolve"):
		fn.Fn = func(vm runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			inputlog.Unknown("net." + name)
			return call(vm, args)
		}
	}
}

// dialAddr returns the remote address of a Dial call: the second argument of
// Dial and DialTimeout, a string, and the last one of the others, a net.Addr.
func dialAddr(args []runtime.Value) string {
	if len(args) < 2 {
		return ""
	}
	if s, ok := runtime.Unwrap(args[1]).(string); ok {
		return s
	}
	if addr, ok := hostbridge.GoNative(args[len(args)-1]).(net.Addr); ok {
		return addr.String()
	}
	return ""
}

// net pointer/addr unwrappers: a script &net.TCPAddr{...} arrives at a
// host call boundary as a GoValue box, unboxed by hostbridge.GoNative upstream;
// nil stays a nil pointer like Go's optional-addr arguments.
func tcpAddrOf(v any) *net.TCPAddr { t, _ := v.(*net.TCPAddr); return t }

func udpAddrOf(v any) *net.UDPAddr { t, _ := v.(*net.UDPAddr); return t }

func unixAddrOf(v any) *net.UnixAddr { t, _ := v.(*net.UnixAddr); return t }

func ipAddrOf(v any) *net.IPAddr { t, _ := v.(*net.IPAddr); return t }

func netIfaceOf(v any) *net.Interface { t, _ := v.(*net.Interface); return t }

func netFileOf(unwrapFile func(any) *os.File, v any) *os.File {
	return unwrapFile(v)
}

func addrPortOf(v any) netip.AddrPort { t, _ := v.(netip.AddrPort); return t }

func hostString(name string, zero any) *runtime.TypeDef {
	return &runtime.TypeDef{Name: "net." + name, Kind: runtime.KindNamedBasic, Anon: ast.NewIdent("string"), HostScalar: zero}
}
