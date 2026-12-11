package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/n0madic/go-hdrezka"
)

var historyFile string

type EpisodeRecord struct {
	Season   int       `json:"season"`
	Episode  int       `json:"episode"`
	TimePos  float64   `json:"time_pos"`
	LastSeen time.Time `json:"last_seen"`
}

type TranslationRecord struct {
	Name     string                    `json:"name"`
	LastSeen time.Time                 `json:"last_seen"`
	Episodes map[string]*EpisodeRecord `json:"episodes"`
}

type TitleRecord struct {
	TitleName    string                        `json:"title_name"`
	URL          string                        `json:"url"`
	LastSeen     time.Time                     `json:"last_seen"`
	Translations map[string]*TranslationRecord `json:"translations"`
}

type LastWatched struct {
	URL         string `json:"url"`
	Translation string `json:"translation"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
}

type History struct {
	LastWatched *LastWatched            `json:"last_watched"`
	Titles      map[string]*TitleRecord `json:"titles"`
}

var appHistory History

func loadHistory() {
	appHistory = History{Titles: make(map[string]*TitleRecord)}
	data, err := os.ReadFile(historyFile)
	if os.IsNotExist(err) {
		// При запуске из папки win подхватываем историю исходного проекта.
		if exe, exeErr := os.Executable(); exeErr == nil {
			oldHistory := filepath.Join(filepath.Dir(exe), "..", "history.json")
			data, err = os.ReadFile(oldHistory)
			if err == nil {
				defer saveHistory()
			}
		}
	}
	if err == nil {
		if err := json.Unmarshal(data, &appHistory); err != nil {
			log.Printf("Не удалось прочитать историю: %v", err)
		}
	}
	if appHistory.Titles == nil {
		appHistory.Titles = make(map[string]*TitleRecord)
	}
}

func saveHistory() {
	data, err := json.MarshalIndent(appHistory, "", "  ")
	if err != nil {
		log.Printf("Не удалось подготовить историю: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(historyFile), 0700); err != nil {
		log.Printf("Не удалось создать папку истории: %v", err)
		return
	}
	if err := os.WriteFile(historyFile, data, 0600); err != nil {
		log.Printf("Не удалось сохранить историю: %v", err)
	}
}

func updateHistory(url, title, transName string, season, episode int, timePos float64) {
	now := time.Now()

	if _, ok := appHistory.Titles[url]; !ok {
		appHistory.Titles[url] = &TitleRecord{
			TitleName:    title,
			URL:          url,
			Translations: make(map[string]*TranslationRecord),
		}
	}
	titleRec := appHistory.Titles[url]
	titleRec.LastSeen = now

	if _, ok := titleRec.Translations[transName]; !ok {
		titleRec.Translations[transName] = &TranslationRecord{
			Name:     transName,
			Episodes: make(map[string]*EpisodeRecord),
		}
	}
	transRec := titleRec.Translations[transName]
	transRec.LastSeen = now

	epKey := fmt.Sprintf("S%dE%d", season, episode)
	if _, ok := transRec.Episodes[epKey]; !ok {
		transRec.Episodes[epKey] = &EpisodeRecord{Season: season, Episode: episode}
	}
	epRec := transRec.Episodes[epKey]
	epRec.TimePos = timePos
	epRec.LastSeen = now

	appHistory.LastWatched = &LastWatched{
		URL:         url,
		Translation: transName,
		Season:      season,
		Episode:     episode,
	}
	saveHistory()
}

func getSavedTime(url, transName string, season, episode int) float64 {
	epKey := fmt.Sprintf("S%dE%d", season, episode)
	if t, ok := appHistory.Titles[url]; ok {
		if tr, ok := t.Translations[transName]; ok {
			if ep, ok := tr.Episodes[epKey]; ok {
				return ep.TimePos
			}
		}
	}
	return 0
}

func deleteHistoryTitle(url string) bool {
	if _, ok := appHistory.Titles[url]; !ok {
		return false
	}
	delete(appHistory.Titles, url)
	if appHistory.LastWatched != nil && appHistory.LastWatched.URL == url {
		appHistory.LastWatched = nil
	}
	saveHistory()
	return true
}

type QualityStream struct {
	Quality string
	URL     string
}

func parseStreamURLs(raw string) []QualityStream {
	var streams []QualityStream
	re := regexp.MustCompile(`\[([^\]]+)\](https?://[^,]+)`)
	matches := re.FindAllStringSubmatch(raw, -1)
	htmlRe := regexp.MustCompile(`<[^>]*>`)

	for _, match := range matches {
		if len(match) < 3 {
			continue
		}
		q := strings.TrimSpace(htmlRe.ReplaceAllString(match[1], ""))
		urls := strings.Split(match[2], " or ")
		if len(urls) > 0 {
			streams = append(streams, QualityStream{Quality: q, URL: strings.TrimSpace(urls[0])})
		}
	}
	return streams
}

func playMPV(streamURL, title string, startTime float64, indicator *loadingIndicator, ui *terminalUI, translation, quality string) (float64, error) {
	defer restoreConsole()
	ipc := mpvIPCAddress()
	defer os.Remove(ipc)
	cmd := exec.Command(mpvBinary, streamURL,
		"--title="+title,
		"--input-ipc-server="+ipc,
		fmt.Sprintf("--start=%f", startTime),
		"--term-status-msg=MPV_EXIT_TIME=${=time-pos}",
	)

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return startTime, fmt.Errorf("mpv: %w", err)
	}
	processDone := make(chan struct{})
	watcherDone := make(chan struct{})
	go indicator.waitForMPVReady(ipc, processDone, watcherDone, func() {
		ui.nowPlaying(title, "", translation, quality, false)
		minimizeConsole()
	}, ui.drawPlaybackProgress)
	err := cmd.Wait()
	close(processDone)
	<-watcherDone
	if err != nil {
		return startTime, fmt.Errorf("mpv: %w", err)
	}

	outStr := outBuf.String()
	re := regexp.MustCompile(`MPV_EXIT_TIME=([\d\.]+)`)

	matches := re.FindAllStringSubmatch(outStr, -1)

	if len(matches) > 0 {
		lastMatch := matches[len(matches)-1]
		if t, err := strconv.ParseFloat(lastMatch[1], 64); err == nil {
			return t, nil
		}
	}
	return startTime, nil
}

func main() {
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatalf("Не удалось определить папку настроек: %v", err)
	}
	historyFile = filepath.Join(configDir, "rezka-cli", "history.json")
	loadHistory()
	if !ensureMPV() {
		return
	}
	offerChafa()
	client := hdrezka.New().WithAntiBotSolver(true)
	mirrors := []string{"https://hdrezka-home.tv", "https://hdrezka.ag", "https://rezka.ag", "https://hdrzk.org"}
	if custom := os.Getenv("REZKA_URL"); custom != "" {
		parsedURL, err := url.Parse(custom)
		if err != nil || parsedURL.Scheme != "https" || parsedURL.Host == "" {
			log.Fatal("REZKA_URL должен быть полным HTTPS-адресом")
		}
		mirrors = append([]string{custom}, mirrors...)
	}
	client.WithMirrors(mirrors...)
	ui := newTerminalUI()
	for {
		indicator := ui.startLoading("Проверяю доступность сайта…")
		connectErr := client.Init()
		indicator.Stop()
		if connectErr == nil {
			ui.notice = "Сайт доступен: " + client.URL.Host
			break
		} else {
			ui.notice = "Сайт недоступен: " + connectErr.Error()
		}
		retry := false
		for !retry {
			choice, back, err := ui.choose("Нет соединения", "Проверьте интернет или задайте REZKA_URL", []string{"Повторить проверку", "Проверить обновления", "Выйти"}, 0)
			if err != nil || back {
				return
			}
			switch choice {
			case 0:
				retry = true
			case 1:
				if err := checkUpdateUI(ui); err != nil {
					return
				}
			default:
				return
			}
		}
	}
	runApp(client)
}
