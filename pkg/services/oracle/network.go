package oracle

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"syscall"

	"github.com/nspcc-dev/neo-go/pkg/config"
)

// reservedCIDRs is a list of ip addresses for private networks.
// https://tools.ietf.org/html/rfc6890
var reservedCIDRs = []string{
	// IPv4
	"10.0.0.0/8",     // private IPv4
	"100.64.0.0/10",  // CGNAT
	"127.0.0.0/8",    // loopback
	"169.254.0.0/16", // link-local / APIPA
	"172.16.0.0/12",  // private IPv4 (private class B)
	"192.0.0.0/24",
	"192.168.0.0/16", // private IPv4 (private class C)
	"198.18.0.0/15",  // benchmarking
	// IPv6
	"64:ff9b:1::/48",        // local-use NAT64
	"fe80::/10",             // link-local / APIPA
	"fc00::/7", "fec0::/10", // unique/site local IPv6
}

// 6to4 prefix (2002::/16) embedding an IPv4 address.
// Ref. https://github.com/neo-project/neo-node/blob/36904b643ac6e979d5d2a6782034038c9db20732/plugins/OracleService/Helper.cs#L60.
var v6tov4CIDR = "2002::/16"

// Well-known NAT64 prefix (64:ff9b::/96) embedding an IPv4 address in the last 4 bytes.
var nat64CIDR = "64:ff9b::/96"

var (
	privateNets = make([]net.IPNet, 0, len(reservedCIDRs))
	v6tov4Net   net.IPNet
	nat64Net    net.IPNet
)

func init() {
	for i := range reservedCIDRs {
		_, ipNet, err := net.ParseCIDR(reservedCIDRs[i])
		if err != nil {
			panic(err)
		}
		privateNets = append(privateNets, *ipNet)
	}
	_, ipNet, err := net.ParseCIDR(v6tov4CIDR)
	if err != nil {
		panic(err)
	}
	v6tov4Net = *ipNet
	_, ipNet, err = net.ParseCIDR(nat64CIDR)
	if err != nil {
		panic(err)
	}
	nat64Net = *ipNet
}

func isReserved(ip net.IP) bool {
	if !ip.IsGlobalUnicast() {
		return true
	}
	// 6to4 prefix (2002::/16) embedding an IPv4 address, extract the embedded IPv4 bytes (from 2 to 5).
	// Ref. https://github.com/neo-project/neo-node/blob/36904b643ac6e979d5d2a6782034038c9db20732/plugins/OracleService/Helper.cs#L62
	if v6tov4Net.Contains(ip) {
		return isReserved(ip[2:6])
	}
	// Well-known NAT64 prefix (64:ff9b::/96) embedding an IPv4 address, extract the embedded IPv4 bytes (from 12 to 15).
	// Local-use NAT64 (64:ff9b:1::/48) is rejected unconditionally via reservedCIDRs.
	// Ref. https://github.com/neo-project/neo-node/blob/be5fac32fa8f5200556529a24f41abd8d0e5f0c3/plugins/OracleService/Helper.cs#L70-L79
	if nat64Net.Contains(ip) {
		return isReserved(ip[12:16])
	}
	return slices.ContainsFunc(privateNets, func(pn net.IPNet) bool {
		return pn.Contains(ip)
	})
}

func getDefaultClient(cfg config.OracleConfiguration) *http.Client {
	d := &net.Dialer{}
	if !cfg.AllowPrivateHost {
		// Control is used after request URI is resolved and network connection (network
		// file descriptor) is created, but right before listening/dialing
		// is started.
		// `address` represents a resolved IP address in the format of ip:port. `address`
		// is presented in its final (resolved) form that was used directly for network
		// connection establishing.
		// Control is called for each item in the set of IP addresses got from request
		// URI resolving. The first network connection with address that passes Control
		// function will be used for further request processing. Network connection
		// with address that failed Control will be ignored. If all the connections
		// fail Control, the most relevant error (the one from the first address)
		// will be returned after `Client.Do`.
		d.Control = func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: failed to split address %s: %w", ErrRestrictedRedirect, address, err)
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("%w: failed to parse IP address %s", ErrRestrictedRedirect, address)
			}
			if isReserved(ip) {
				return fmt.Errorf("%w: IP is not global unicast", ErrRestrictedRedirect)
			}
			return nil
		}
	}
	var client http.Client
	client.Transport = &http.Transport{
		DisableKeepAlives: true,
		// Do not set DialTLSContext, so that DialContext will be used to establish the
		// connection. After that, TLS connection will be added to a persistent connection
		// by standard library code and handshaking will be performed.
		DialContext: d.DialContext,
	}
	client.Timeout = cfg.RequestTimeout
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirections { // from https://github.com/neo-project/neo-modules/pull/698
			return fmt.Errorf("%w: %d redirections are reached", ErrRestrictedRedirect, maxRedirections)
		}
		if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			lastHop := via[len(via)-1].URL
			return fmt.Errorf("%w: redirected from secure URL %s to insecure URL %s", ErrRestrictedRedirect, lastHop, req.URL)
		}
		return nil
	}
	return &client
}
