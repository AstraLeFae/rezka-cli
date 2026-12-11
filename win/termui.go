package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

var errQuit = errors.New("выход")

type terminalUI struct {
	interactive    bool
	color          bool
	input          *bufio.Reader
	notice         string
	deleted        bool
	preview        func(int) previewPane
	imageCache     map[string][]string
	imageGraphics  map[string][]byte
	imageFailed    map[string]time.Time
	imageWait      map[string]bool
	imageReady     chan previewImage
	imageCancel    func()
	activeImage    string
	imageSpinnerX  int
	imageSpinnerY  int
	imageSpinFrame int
	imageGraphicX  int
	imageGraphicY  int
	kittenPath     string
	kittenImageID  uint32
	kittenVisible  bool
	headerRows     int
	progressRow    int
	progressLast   string
	siteClient     *http.Client
}

func newTerminalUI() *terminalUI {
	enableVirtualTerminalOutput()
	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	u := &terminalUI{interactive: interactive, color: interactive && os.Getenv("NO_COLOR") == "", input: bufio.NewReader(os.Stdin), imageCache: make(map[string][]string), imageGraphics: make(map[string][]byte), imageFailed: make(map[string]time.Time), imageWait: make(map[string]bool), imageReady: make(chan previewImage, 32)}
	u.initKitten()
	return u
}

func (u *terminalUI) tint(code, value string) string {
	if !u.color {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

func (u *terminalUI) clear() {
	if u.interactive {
		u.clearKitten()
		fmt.Print("\x1b[2J\x1b[H")
	} else {
		fmt.Println()
	}
}

func (u *terminalUI) printf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if u.interactive {
		message = strings.ReplaceAll(message, "\n", "\r\n")
	}
	fmt.Print(message)
}

func (u *terminalUI) header(title, context string) {
	u.clear()
	u.headerRows = 2
	if context != "" {
		u.headerRows++
	}
	if u.notice != "" {
		u.headerRows += 2
	}
	u.printf("%s  %s\n", u.tint("1;36", "◆ rezka-cli"), u.tint("1", title))
	if context != "" {
		u.printf("%s\n", u.tint("2", context))
	}
	u.printf("%s\n", u.tint("2;36", strings.Repeat("─", 48)))
	if u.notice != "" {
		u.printf("%s %s\n\n", u.tint("1;33", "!"), u.notice)
	}
}

func (u *terminalUI) loading(message string) {
	u.clear()
	fmt.Printf("%s\n", message)
}

func (u *terminalUI) nowPlaying(title, episode, translation, quality string, playlist bool) {
	u.clear()
	u.printf("%s  %s\n", u.tint("1;36", "◆ rezka-cli"), u.tint("1", "Сейчас играет"))
	u.printf("%s\n\n", u.tint("2;36", strings.Repeat("─", 48)))
	u.printf("  %s\n", u.tint("1", strings.TrimSpace(fitLine(title, terminalWidth()-4))))
	if episode != "" {
		u.printf("  %s\n", u.tint("2", episode))
	}
	u.progressRow = 6
	if episode != "" {
		u.progressRow++
	}
	u.progressLast = ""
	u.printf("\n  %s\n", "────────────────────  00:00  ·  осталось —")
	u.printf("\n  %s  ·  %s\n", translation, quality)
	u.printf("\n%s\n", u.tint("2", "Управление — в окне mpv. Закройте плеер, чтобы вернуться."))
	if playlist {
		u.printf("%s\n", u.tint("2", "Соседние серии: кнопки плейлиста или < / >."))
	}
}

type keyEvent struct {
	kind string
	text string
}

func readByte() (byte, error) {
	var b [1]byte
	_, err := os.Stdin.Read(b[:])
	return b[0], err
}

func enableVirtualTerminalOutput() {
	handle := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(handle, &mode) == nil {
		_ = windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}

func hasPendingInput() bool {
	status, err := windows.WaitForSingleObject(windows.Handle(os.Stdin.Fd()), 70)
	return err == nil && status == windows.WAIT_OBJECT_0
}

func readKey() (keyEvent, error) {
	b, err := readByte()
	if err != nil {
		return keyEvent{}, err
	}
	switch b {
	case 3:
		return keyEvent{kind: "quit"}, nil
	case 13, 10:
		return keyEvent{kind: "enter"}, nil
	case 127, 8:
		return keyEvent{kind: "backspace"}, nil
	case 27:
		if !hasPendingInput() {
			return keyEvent{kind: "escape"}, nil
		}
		second, err := readByte()
		if err != nil || second != '[' {
			return keyEvent{kind: "escape"}, nil
		}
		third, err := readByte()
		if err != nil {
			return keyEvent{kind: "escape"}, nil
		}
		switch third {
		case 'A':
			return keyEvent{kind: "up"}, nil
		case 'B':
			return keyEvent{kind: "down"}, nil
		case 'H':
			return keyEvent{kind: "home"}, nil
		case 'F':
			return keyEvent{kind: "end"}, nil
		case '3':
			if hasPendingInput() {
				_, _ = readByte() // '~' in the Delete sequence
			}
			return keyEvent{kind: "delete"}, nil
		}
		return keyEvent{kind: "ignore"}, nil
	}
	if b < 32 {
		return keyEvent{kind: "ignore"}, nil
	}
	width := 1
	if b&0xe0 == 0xc0 {
		width = 2
	} else if b&0xf0 == 0xe0 {
		width = 3
	} else if b&0xf8 == 0xf0 {
		width = 4
	}
	buf := []byte{b}
	for len(buf) < width {
		part, err := readByte()
		if err != nil {
			return keyEvent{}, err
		}
		buf = append(buf, part)
	}
	return keyEvent{kind: "char", text: string(buf)}, nil
}

func terminalHeight() int {
	_, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || height < 12 {
		return 24
	}
	return height
}

func (u *terminalUI) choose(title, context string, options []string, selected int) (int, bool, error) {
	if len(options) == 0 {
		return -1, true, nil
	}
	if selected < 0 || selected >= len(options) {
		selected = 0
	}
	if !u.interactive {
		u.header(title, context)
		for i, option := range options {
			fmt.Printf("  %d) %s\n", i+1, option)
		}
		fmt.Printf("Выбор (%d; 0 — назад): ", selected+1)
		line, err := u.input.ReadString('\n')
		if err != nil && line == "" {
			return -1, false, errQuit
		}
		line = strings.TrimSpace(line)
		if title == "История" && strings.EqualFold(line, "del") {
			u.deleted = true
			return selected, false, nil
		}
		if line == "0" || strings.EqualFold(line, "b") {
			return -1, true, nil
		}
		if line == "" {
			return selected, false, nil
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 || n > len(options) {
			u.notice = "Выберите номер из списка."
			return u.choose(title, context, options, selected)
		}
		u.notice = ""
		return n - 1, false, nil
	}

	state, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return -1, false, err
	}
	defer term.Restore(int(os.Stdin.Fd()), state)
draw:
	for {
		u.header(title, context)
		visible := terminalHeight() - 9
		if visible < 4 {
			visible = 4
		}
		start := selected - visible/2
		if start < 0 {
			start = 0
		}
		if start > len(options)-visible {
			start = len(options) - visible
		}
		if start < 0 {
			start = 0
		}
		end := start + visible
		if end > len(options) {
			end = len(options)
		}
		if u.preview != nil && terminalWidth() >= 95 {
			u.renderWide(options, selected, start, end)
		} else {
			if start > 0 {
				u.printf("  ↑ ещё %d\n", start)
			}
			for i := start; i < end; i++ {
				if i == selected {
					u.printf("  %s %s\n", u.tint("1;36", "❯"), u.tint("1", options[i]))
				} else {
					u.printf("    %s\n", options[i])
				}
			}
			if end < len(options) {
				u.printf("  ↓ ещё %d\n", len(options)-end)
			}
		}
		u.printf("\n%s\n", u.tint("2", "↑/↓ выбрать  ·  Enter открыть  ·  Esc назад  ·  Ctrl+C выход"))
		u.drawKitten()
		for u.hasPendingImage() {
			if u.acceptImage() {
				continue draw
			}
			if hasPendingInput() {
				break
			}
			u.tickImageSpinner()
		}
		key, err := readKey()
		if err != nil {
			return -1, false, err
		}
		switch key.kind {
		case "up":
			selected = (selected - 1 + len(options)) % len(options)
		case "down":
			selected = (selected + 1) % len(options)
		case "home":
			selected = 0
		case "end":
			selected = len(options) - 1
		case "escape":
			u.notice = ""
			return -1, true, nil
		case "quit":
			return -1, false, errQuit
		case "enter":
			u.notice = ""
			return selected, false, nil
		case "delete":
			if title == "История" {
				u.deleted = true
				return selected, false, nil
			}
		case "char":
			if key.text == "j" {
				selected = (selected + 1) % len(options)
			} else if key.text == "k" {
				selected = (selected - 1 + len(options)) % len(options)
			}
		}
	}
}

func (u *terminalUI) askText(title, context, initial string) (string, bool, error) {
	if !u.interactive {
		u.header(title, context)
		fmt.Print("Название (пусто — назад): ")
		line, err := u.input.ReadString('\n')
		if err != nil && line == "" {
			return "", false, errQuit
		}
		line = strings.TrimSpace(line)
		return line, line == "", nil
	}
	state, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return "", false, err
	}
	defer term.Restore(int(os.Stdin.Fd()), state)
	value := []rune(initial)
	for {
		u.header(title, context)
		u.printf("Название: %s▌\n\n", string(value))
		u.printf("Введите название и нажмите Enter. Esc — назад, Ctrl+C — выход\n")
		key, err := readKey()
		if err != nil {
			return "", false, err
		}
		switch key.kind {
		case "escape":
			return "", true, nil
		case "quit":
			return "", false, errQuit
		case "backspace":
			if len(value) > 0 {
				value = value[:len(value)-1]
			}
		case "enter":
			query := strings.TrimSpace(string(value))
			if query != "" {
				u.notice = ""
				return query, false, nil
			}
		case "char":
			value = append(value, []rune(key.text)...)
		}
	}
}

func isInputEnd(err error) bool {
	return errors.Is(err, errQuit) || errors.Is(err, io.EOF)
}
