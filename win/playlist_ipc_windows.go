package main

import (
	"net"
	"time"

	winio "github.com/Microsoft/go-winio"
)

func dialMPVIPC(path string) (net.Conn, error) {
	timeout := 500 * time.Millisecond
	return winio.DialPipe(path, &timeout)
}
