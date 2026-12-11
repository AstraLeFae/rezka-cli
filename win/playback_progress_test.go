package main

import (
	"strings"
	"testing"
)

func TestPlaybackProgress(t *testing.T) {
	line := playbackProgress(65, 125)
	if !strings.Contains(line, "01:05") || !strings.Contains(line, "осталось 01:00") {
		t.Fatalf("неверное время: %q", line)
	}
	if got := strings.Count(line, "━"); got != 10 {
		t.Fatalf("заполнено %d из 20 делений вместо 10", got)
	}
	if got := playbackProgress(3661, 0); !strings.Contains(got, "1:01:01") || !strings.Contains(got, "осталось —") {
		t.Fatalf("неизвестная длительность: %q", got)
	}
}
