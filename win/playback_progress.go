package main

import (
	"fmt"
	"math"
	"strings"
)

func playbackClock(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	total := int(seconds)
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, total/60%60, total%60)
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

func playbackProgress(elapsed, duration float64) string {
	width := 20
	filled := 0
	remaining := "осталось —"
	if duration > 0 && !math.IsNaN(duration) && !math.IsInf(duration, 0) {
		filled = int(math.Min(1, math.Max(0, elapsed/duration))*float64(width) + 0.5)
		remaining = "осталось " + playbackClock(math.Max(0, duration-elapsed))
	}
	return "  " + strings.Repeat("━", filled) + strings.Repeat("─", width-filled) + "  " + playbackClock(elapsed) + "  ·  " + remaining
}

func (u *terminalUI) drawPlaybackProgress(elapsed, duration float64) {
	if !u.interactive || u.progressRow == 0 {
		return
	}
	line := playbackProgress(elapsed, duration)
	if line == u.progressLast {
		return
	}
	u.progressLast = line
	fmt.Printf("\x1b7\x1b[%d;1H\x1b[2K%s\x1b8", u.progressRow, line)
}
