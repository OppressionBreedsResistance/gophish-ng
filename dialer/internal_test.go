package dialer

import (
	"net"
	"testing"
)

var addresses = map[string]bool{ // whether they are internal
	"1.1.1.1:80":                  false,
	"[2606:4700:4700::1111]:80":   false,
	"0.0.0.0:80":                  true,
	"127.0.0.1:80":                true,
	"127.8.8.8:80":                true,
	"10.1.2.3:80":                 true,
	"172.31.0.1:80":               true,
	"192.168.1.1:80":              true,
	"100.100.100.200:80":          true,
	"169.254.169.254:80":          true,
	"[::]:80":                     true,
	"[::1]:80":                    true,
	"[::ffff:127.0.0.1]:80":       true,
	"[::ffff:169.254.169.254]:80": true,
	"[64:ff9b::a9fe:a9fe]:80":     true,
	"[2002:7f00:1::]:80":          true,
	"[fd00:ec2::254]:80":          true,
	"[fe80::1]:80":                true,
	"[ff02::1]:80":                true,
}

func check(t *testing.T, d *net.Dialer, address string, allowed bool) {
	t.Helper()
	host, _, _ := net.SplitHostPort(address)
	network := "tcp6"
	if net.ParseIP(host).To4() != nil {
		network = "tcp4"
	}
	if err := d.Control(network, address, nil); (err == nil) != allowed {
		t.Errorf("%s: %v", address, err)
	}
}

// Naming the internal hosts that are allowed must not cut off the Internet.
func TestAllowedHostsKeepTheInternet(t *testing.T) {
	d := &RestrictedDialer{}
	if err := d.SetAllowedHosts([]string{"10.1.2.3", "::1"}); err != nil {
		t.Fatal(err)
	}
	for address, internal := range addresses {
		check(t, d.Dialer(), address, !internal || address == "10.1.2.3:80" || address == "[::1]:80")
	}
}
