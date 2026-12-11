package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"

	"golang.org/x/term"
)

type previewPane struct {
	Title     string
	Lines     []string
	Poster    string
	DetailURL string
}

type previewImage struct {
	url      string
	rows     []string
	graphics []byte
}

type posterRender struct {
	rows     []string
	graphics []byte
}

func terminalWidth() int {
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return 80
	}
	return width
}

func plainWidth(s string) int {
	width := 0
	for len(s) > 0 {
		if strings.HasPrefix(s, "\x1b[") {
			if end := strings.IndexByte(s, 'm'); end >= 0 {
				s = s[end+1:]
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(s)
		width++
		s = s[size:]
	}
	return width
}

func fitLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if plainWidth(s) <= width {
		return s + strings.Repeat(" ", width-plainWidth(s))
	}
	runes := []rune(s)
	if width == 1 {
		return "…"
	}
	return string(runes[:width-1]) + "…"
}

func wrapLine(s string, width int) []string {
	if width < 1 {
		return nil
	}
	if s == "" {
		return []string{""}
	}
	words := strings.Fields(s)
	var lines []string
	line := ""
	for _, word := range words {
		for utf8.RuneCountInString(word) > width {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			runes := []rune(word)
			lines = append(lines, string(runes[:width]))
			word = string(runes[width:])
		}
		if word == "" {
			continue
		}
		if line == "" {
			line = word
		} else if utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= width {
			line += " " + word
		} else {
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func (u *terminalUI) renderWide(options []string, selected, start, end int) {
	width := terminalWidth()
	leftWidth := width / 2
	if leftWidth > 58 {
		leftWidth = 58
	}
	rightWidth := width - leftWidth - 5
	pane := u.preview(selected)
	left := make([]string, 0, end-start+2)
	if start > 0 {
		left = append(left, fmt.Sprintf("↑ ещё %d", start))
	}
	for i := start; i < end; i++ {
		prefix := "  "
		if i == selected {
			prefix = "❯ "
		}
		left = append(left, prefix+options[i])
	}
	if end < len(options) {
		left = append(left, fmt.Sprintf("↓ ещё %d", len(options)-end))
	}
	right := []string{pane.Title, strings.Repeat("─", rightWidth)}
	if pane.Poster != "" || pane.DetailURL != "" {
		right = append(right, u.posterRows(pane, leftWidth+5, u.headerRows+2)...)
	} else {
		u.stopImage()
	}
	for _, line := range pane.Lines {
		right = append(right, wrapLine(line, rightWidth)...)
	}
	rows := len(left)
	if len(right) > rows {
		rows = len(right)
	}
	maxRows := terminalHeight() - 7
	if maxRows < 5 {
		maxRows = 5
	}
	if rows > maxRows {
		rows = maxRows
	}
	for i := 0; i < rows; i++ {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if strings.HasPrefix(l, "❯ ") {
			l = u.tint("1;36", fitLine(l, leftWidth))
		} else {
			l = fitLine(l, leftWidth)
		}
		u.printf("  %s %s %s\n", l, u.tint("2;36", "│"), fitLine(r, rightWidth))
	}
}

func (u *terminalUI) posterRows(pane previewPane, x, y int) []string {
	if !u.color || u.kittenPath == "" || pane.DetailURL == "" {
		return nil
	}
	width := 40
	if available := terminalWidth() - 66; available < width {
		width = available
	}
	height := terminalHeight() - 10
	if height > 18 {
		height = 18
	}
	if height < 8 {
		height = 8
	}
	source := pane.DetailURL
	if source == "" {
		source = pane.Poster
	}
	key := fmt.Sprintf("%s|%dx%d@%dx%d", source, width, height, x, y)
	if u.activeImage != key {
		u.stopImage()
		u.activeImage = key
	}
	if rows, ok := u.imageCache[key]; ok {
		u.imageSpinnerX = 0
		return rows
	}
	if until, failed := u.imageFailed[key]; failed {
		if time.Now().Before(until) {
			u.imageSpinnerX = 0
			return nil
		}
		delete(u.imageFailed, key)
	}
	u.imageSpinnerX, u.imageSpinnerY = x+1, y+1
	u.imageSpinFrame = 0
	if !u.imageWait[key] {
		u.imageWait[key] = true
		ctx, cancel := context.WithCancel(context.Background())
		u.imageCancel = cancel
		go func() {
			select {
			case <-time.After(180 * time.Millisecond):
			case <-ctx.Done():
				return
			}
			rendered := downloadPoster(ctx, pane.DetailURL, u.siteClient, width, height, x, y, u.kittenPath, u.kittenImageID)
			if ctx.Err() != nil {
				return
			}
			select {
			case u.imageReady <- previewImage{key, rendered.rows, rendered.graphics}:
			default:
			}
		}()
	}
	return []string{"⠋ Обложка загружается…", ""}
}

func (u *terminalUI) tickImageSpinner() {
	if u.imageSpinnerX == 0 || !u.interactive {
		return
	}
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	u.imageSpinFrame++
	fmt.Printf("\x1b7\x1b[%d;%dH%s Обложка загружается…\x1b8", u.imageSpinnerY, u.imageSpinnerX, frames[u.imageSpinFrame%len(frames)])
}

func (u *terminalUI) stopImage() {
	u.imageSpinnerX = 0
	if u.imageCancel != nil {
		u.imageCancel()
		u.imageCancel = nil
	}
	if u.activeImage != "" {
		delete(u.imageWait, u.activeImage)
		u.activeImage = ""
	}
}

func (u *terminalUI) hasPendingImage() bool { return len(u.imageWait) > 0 }

func (u *terminalUI) acceptImage() bool {
	select {
	case result := <-u.imageReady:
		delete(u.imageWait, result.url)
		if len(result.graphics) == 0 {
			u.imageFailed[result.url] = time.Now().Add(30 * time.Second)
		} else {
			u.imageCache[result.url] = result.rows
			u.imageGraphics[result.url] = result.graphics
		}
		return result.url == u.activeImage
	default:
		return false
	}
}

func downloadPoster(ctx context.Context, detailURL string, siteClient *http.Client, width, height, x, y int, kittenPath string, kittenID uint32) posterRender {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if siteClient == nil || kittenPath == "" {
		return posterRender{}
	}
	cover := fetchDetailCover(ctx, siteClient, detailURL)
	if cover == "" {
		return posterRender{}
	}
	data := fetchPosterBytes(ctx, siteClient, cover, detailURL)
	if len(data) == 0 {
		return posterRender{}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 400 || config.Height < 550 || config.Width > 10000 || config.Height > 10000 || int64(config.Width)*int64(config.Height) > 20_000_000 {
		return posterRender{}
	}
	graphics := kittenPoster(ctx, kittenPath, data, width, height, x, y, kittenID)
	if len(graphics) == 0 {
		return posterRender{}
	}
	return posterRender{rows: make([]string, height+1), graphics: graphics}
}

func fetchPosterBytes(ctx context.Context, client *http.Client, rawURL, detailURL string) []byte {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", previewUserAgent)
	req.Header.Set("Referer", detailURL)
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (12<<20)+1))
	if err != nil || len(data) > 12<<20 {
		return nil
	}
	return data
}

const previewUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

func fetchDetailCover(ctx context.Context, client *http.Client, rawURL string) string {
	pageURL, err := url.Parse(rawURL)
	if err != nil || pageURL.Scheme != "https" || pageURL.Host == "" {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", previewUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	doc, err := goquery.NewDocumentFromReader(io.LimitReader(resp.Body, 3<<20))
	if err != nil {
		return ""
	}
	cover := doc.Find("a[data-imagelightbox=cover]").AttrOr("href", "")
	parsed, err := url.Parse(cover)
	if err != nil || cover == "" {
		return ""
	}
	resolved := pageURL.ResolveReference(parsed)
	if resolved.Scheme != "https" {
		return ""
	}
	return resolved.String()
}

func (u *terminalUI) initKitten() {
	if !u.color || runtime.GOOS != "linux" || os.Getenv("TMUX") != "" {
		return
	}
	if os.Getenv("KITTY_WINDOW_ID") == "" && !strings.Contains(strings.ToLower(os.Getenv("TERM")), "kitty") {
		return
	}
	path, err := exec.LookPath("kitten")
	if err != nil {
		return
	}
	var random [4]byte
	if _, err := rand.Read(random[:]); err != nil {
		return
	}
	u.kittenPath = path
	u.kittenImageID = binary.BigEndian.Uint32(random[:]) | 1
}

func (u *terminalUI) clearKitten() {
	if u.kittenVisible {
		fmt.Printf("\x1b_Ga=d,d=I,i=%d\x1b\\", u.kittenImageID)
		u.kittenVisible = false
	}
}

func (u *terminalUI) drawKitten() {
	graphics := u.imageGraphics[u.activeImage]
	if len(graphics) == 0 {
		return
	}
	fmt.Print("\x1b7")
	_, _ = os.Stdout.Write(graphics)
	fmt.Print("\x1b8")
	u.kittenVisible = true
}

func kittenPoster(ctx context.Context, path string, data []byte, width, height, x, y int, id uint32) []byte {
	args := []string{"icat", "--place=" + fmt.Sprintf("%dx%d@%dx%d", width, height, x, y), "--align=left", "--scale-up=yes", "--transfer-mode=stream", "--passthrough=none", "--loop=0", "--stdin=yes", "--image-id=" + fmt.Sprint(id), "--use-window-size=" + kittenWindowSize()}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.Output()
	if err != nil || len(output) == 0 || len(output) > 2<<20 {
		return nil
	}
	return output
}
