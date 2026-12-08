package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func kittenWindowSize() string {
	cols, rows := terminalWidth(), terminalHeight()
	pixelsX, pixelsY := cols*10, rows*20
	if ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ); err == nil {
		if ws.Xpixel > 0 {
			pixelsX = int(ws.Xpixel)
		}
		if ws.Ypixel > 0 {
			pixelsY = int(ws.Ypixel)
		}
	}
	return fmt.Sprintf("%d,%d,%d,%d", cols, rows, pixelsX, pixelsY)
}
