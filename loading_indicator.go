package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

type loadingIndicator struct {
	mu      sync.Mutex
	message string
	active  bool
	done    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

func (u *terminalUI) startLoading(message string) *loadingIndicator {
	u.clear()
	indicator := &loadingIndicator{message: message, active: u.interactive}
	if !indicator.active {
		fmt.Fprintln(os.Stdout, message)
		return indicator
	}
	indicator.done = make(chan struct{})
	indicator.stopped = make(chan struct{})
	indicator.draw(0)
	go func() {
		defer close(indicator.stopped)
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		frame := 1
		for {
			select {
			case <-indicator.done:
				return
			case <-ticker.C:
				indicator.draw(frame)
				frame++
			}
		}
	}()
	return indicator
}

func (indicator *loadingIndicator) draw(frame int) {
	indicator.mu.Lock()
	defer indicator.mu.Unlock()
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	fmt.Fprintf(os.Stdout, "\r\x1b[2K%s %s", frames[frame%len(frames)], indicator.message)
}

func (indicator *loadingIndicator) SetMessage(message string) {
	indicator.mu.Lock()
	indicator.message = message
	indicator.mu.Unlock()
	if indicator.active {
		indicator.draw(0)
	} else {
		fmt.Fprintln(os.Stdout, message)
	}
}

func (indicator *loadingIndicator) Stop() {
	indicator.once.Do(func() {
		if !indicator.active {
			return
		}
		close(indicator.done)
		<-indicator.stopped
		indicator.mu.Lock()
		fmt.Fprint(os.Stdout, "\r\x1b[2K")
		indicator.mu.Unlock()
	})
}

func (indicator *loadingIndicator) waitForMPVReady(path string, processDone <-chan struct{}, finished chan<- struct{}, onReady func(), onProgress func(float64, float64)) {
	defer close(finished)
	defer indicator.Stop()
	if !indicator.active {
		return
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		conn, err := dialMPVIPC(path)
		if err == nil {
			defer conn.Close()
			_ = sendMPV(conn, "observe_property", 1, "time-pos")
			_ = sendMPV(conn, "observe_property", 2, "duration")
			go func() {
				<-processDone
				_ = conn.Close()
			}()
			scanner := bufio.NewScanner(conn)
			ready := false
			var elapsed, duration float64
			for scanner.Scan() {
				var event mpvEvent
				if json.Unmarshal(scanner.Bytes(), &event) != nil {
					continue
				}
				if event.Event == "property-change" {
					var value float64
					if json.Unmarshal(event.Data, &value) == nil {
						switch event.Name {
						case "time-pos":
							elapsed = value
						case "duration":
							duration = value
						}
						if ready {
							onProgress(elapsed, duration)
						}
					}
				}
				if event.Event == "playback-restart" && !ready {
					indicator.Stop()
					ready = true
					onReady()
					onProgress(elapsed, duration)
				}
			}
			return
		}
		select {
		case <-processDone:
			return
		case <-ticker.C:
		}
	}
}
