package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	hdrezka "github.com/n0madic/go-hdrezka"
)

func TestSlidingMPVPlaylist(t *testing.T) {
	mpv, err := exec.LookPath("mpv")
	if err != nil {
		t.Skip("mpv не установлен")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg не установлен")
	}
	dir := t.TempDir()
	var videos []string
	for i := 0; i < 4; i++ {
		path := filepath.Join(dir, fmt.Sprintf("%d.mp4", i))
		if output, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=64x64:r=1", "-t", "5", "-c:v", "mpeg4", path).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, output)
		}
		videos = append(videos, path)
	}
	wrapper := filepath.Join(dir, "mpv")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexec \""+mpv+"\" --no-config --pause --vo=null --ao=null \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMPDIR", dir)
	oldHistory, oldPath := appHistory, historyFile
	t.Cleanup(func() { appHistory, historyFile = oldHistory, oldPath })
	historyFile = filepath.Join(dir, "history.json")
	appHistory = History{Titles: make(map[string]*TitleRecord)}
	order := make([]episodeKey, 4)
	cache := make(map[episodeKey]string)
	for i, video := range videos {
		order[i] = episodeKey{1, i + 1}
		cache[order[i]] = video
	}
	a := &app{titleURL: "test", titleName: "Test", translation: &hdrezka.Translation{Name: "test"}}
	items := []playlistItem{{order[0], videos[0]}, {order[1], videos[1]}, {order[2], videos[2]}}
	type result struct {
		key episodeKey
		pos float64
		err error
	}
	finished := make(chan result, 1)
	go func() {
		key, pos, err := a.playSeriesPlaylist(order, items, 1, "1080p", 0, cache)
		finished <- result{key, pos, err}
	}()
	var socketPath string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		matches, _ := filepath.Glob(filepath.Join(dir, "rezka-cli-*.sock"))
		if len(matches) > 0 {
			socketPath = matches[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if socketPath == "" {
		t.Fatal("IPC-сокет mpv не появился")
	}
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	t.Cleanup(func() { _ = sendMPV(conn, "quit") })
	reader := json.NewDecoder(conn)
	command := func(parts ...any) {
		t.Helper()
		if err := sendMPV(conn, parts...); err != nil {
			t.Fatal(err)
		}
	}
	// Wait for the first file to load and for the three-item window to settle.
	ready := false
	for limit := time.Now().Add(5 * time.Second); time.Now().Before(limit); {
		command("get_property", "path")
		var reply struct {
			Data string `json:"data"`
		}
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		if reader.Decode(&reply) == nil && reply.Data == videos[1] {
			ready = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("mpv не открыл начальную серию")
	}
	time.Sleep(300 * time.Millisecond)
	command("playlist-next")
	targets := []struct {
		path string
		next string
	}{{videos[2], "playlist-next"}, {videos[3], "playlist-prev"}, {videos[2], "playlist-prev"}, {videos[1], ""}}
	for _, target := range targets {
		limit := time.Now().Add(5 * time.Second)
		reached := false
		for time.Now().Before(limit) {
			command("get_property", "path")
			var reply struct {
				Data  string `json:"data"`
				Error string `json:"error"`
			}
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			if err := reader.Decode(&reply); err == nil && reply.Data == target.path {
				reached = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !reached {
			t.Fatalf("mpv не перешёл к %s", target.path)
		}
		if target.next != "" {
			time.Sleep(200 * time.Millisecond)
			command(target.next)
		}
	}
	command("quit")
	select {
	case outcome := <-finished:
		if outcome.err != nil || outcome.key != order[1] {
			t.Fatalf("последняя серия: %+v", outcome)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("mpv не завершился")
	}
}
