//go:build !darwin

package speedtest

import "net"

func bypassTunInterface() string { return "" }

func newDialer(string) *net.Dialer { return &net.Dialer{} }
