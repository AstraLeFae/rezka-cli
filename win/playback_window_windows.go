package main

import (
	"os"

	"golang.org/x/sys/windows"
)

var (
	consoleWindow    uintptr
	getConsoleWindow = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow")
	isWindowVisible  = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible")
	showWindow       = windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow")
)

func minimizeConsole() {
	if os.Getenv("WT_SESSION") != "" {
		return
	}
	hwnd, _, _ := getConsoleWindow.Call()
	if hwnd == 0 {
		return
	}
	visible, _, _ := isWindowVisible.Call(hwnd)
	if visible == 0 {
		return
	}
	consoleWindow = hwnd
	showWindow.Call(hwnd, 6) // SW_MINIMIZE
}

func restoreConsole() {
	if consoleWindow != 0 {
		showWindow.Call(consoleWindow, 9) // SW_RESTORE
		consoleWindow = 0
	}
}
