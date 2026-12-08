package main

import (
	"net"
	"time"
)

func dialMPVIPC(path string) (net.Conn, error) {
	return net.DialTimeout("unix", path, 500*time.Millisecond)
}
