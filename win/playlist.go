package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	hdrezka "github.com/n0madic/go-hdrezka"
)

type episodeKey struct{ season, episode int }
type playlistItem struct {
	key episodeKey
	url string
}

type mpvEvent struct {
	Event string          `json:"event"`
	Name  string          `json:"name"`
	Data  json.RawMessage `json:"data"`
}

func (a *app) episodeOrder() []episodeKey {
	var result []episodeKey
	for _, season := range a.episodes.ListSeasons() {
		for _, episode := range a.episodes.ListEpisodes(season) {
			result = append(result, episodeKey{season, episode})
		}
	}
	return result
}

func findEpisode(order []episodeKey, key episodeKey) int {
	for i, candidate := range order {
		if candidate == key {
			return i
		}
	}
	return -1
}

func selectQuality(stream *hdrezka.Stream, preferred string) (string, []QualityStream, error) {
	if stream == nil || stream.URL == "" {
		return "", nil, errors.New("сайт не вернул поток")
	}
	available := parseStreamURLs(stream.URL)
	if len(available) == 0 {
		return "", nil, errors.New("качества не найдены")
	}
	selected := len(available) - 1
	for i, candidate := range available {
		if candidate.Quality == "1080p" {
			selected = i
		}
	}
	for i, candidate := range available {
		if candidate.Quality == preferred {
			selected = i
			break
		}
	}
	return available[selected].URL, available, nil
}

func (a *app) watchSeries(start float64) error {
	order := a.episodeOrder()
	current := episodeKey{a.season, a.episode}
	index := findEpisode(order, current)
	if index < 0 {
		a.ui.notice = "Выбранная серия больше недоступна."
		return nil
	}
	a.ui.loading("Запрашиваю поток…")
	stream, err := a.translation.GetStream(current.season, current.episode)
	if err != nil {
		a.ui.notice = "Не удалось получить поток: " + err.Error()
		return nil
	}
	_, available, err := selectQuality(stream, "")
	if err != nil {
		a.ui.notice = err.Error()
		return nil
	}
	options := make([]string, len(available))
	defaultIndex := len(available) - 1
	for i, item := range available {
		options[i] = item.Quality
		if item.Quality == "1080p" {
			defaultIndex = i
		}
	}
	choice, back, err := a.ui.choose("Качество", a.titleName, options, defaultIndex)
	if err != nil || back {
		return err
	}
	quality := available[choice].Quality
	indicator := a.ui.startLoading("Готовлю соседние серии…")
	defer indicator.Stop()
	cache := map[episodeKey]string{current: available[choice].URL}
	items := make([]playlistItem, 0, 3)
	for j := index - 1; j <= index+1; j++ {
		if j < 0 || j >= len(order) {
			continue
		}
		key := order[j]
		if key != current {
			if _, err := a.resolveEpisodeURL(key, quality, cache); err != nil {
				a.ui.notice = "Не удалось загрузить соседнюю серию: " + err.Error()
				continue
			}
		}
		items = append(items, playlistItem{key, cache[key]})
	}
	startIndex := 0
	for i, item := range items {
		if item.key == current {
			startIndex = i
			break
		}
	}
	indicator.SetMessage("Загружаю видео в mpv…")
	finalKey, finalPos, err := a.playSeriesPlaylist(order, items, startIndex, quality, start, cache, indicator)
	a.season, a.episode = finalKey.season, finalKey.episode
	if err != nil {
		a.ui.notice = "Ошибка mpv: " + err.Error()
		return nil
	}
	updateHistory(a.titleURL, a.titleName, a.translation.Name, a.season, a.episode, finalPos)
	a.ui.notice = fmt.Sprintf("Прогресс сохранён: %.0f сек.", finalPos)
	return nil
}

func (a *app) resolveEpisodeURL(key episodeKey, quality string, cache map[episodeKey]string) (string, error) {
	if url := cache[key]; url != "" {
		return url, nil
	}
	stream, err := a.translation.GetStream(key.season, key.episode)
	if err != nil {
		return "", err
	}
	url, _, err := selectQuality(stream, quality)
	if err != nil {
		return "", err
	}
	cache[key] = url
	return url, nil
}

func mpvIPCAddress() string {
	var random [8]byte
	_, _ = rand.Read(random[:])
	suffix := hex.EncodeToString(random[:])
	if runtime.GOOS == "windows" {
		return `\\.\pipe\rezka-cli-` + suffix
	}
	return os.TempDir() + "/rezka-cli-" + suffix + ".sock"
}

func connectMPV(path string, done <-chan error) (net.Conn, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := dialMPVIPC(path)
		if err == nil {
			return conn, nil
		}
		select {
		case runErr := <-done:
			return nil, fmt.Errorf("mpv завершился до подключения: %v", runErr)
		default:
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, errors.New("не удалось подключиться к mpv")
}

func sendMPV(conn net.Conn, command ...any) error {
	payload, err := json.Marshal(map[string]any{"command": command})
	if err != nil {
		return err
	}
	_, err = conn.Write(append(payload, '\n'))
	return err
}

func (a *app) playSeriesPlaylist(order []episodeKey, items []playlistItem, startIndex int, quality string, start float64, cache map[episodeKey]string, loading ...*loadingIndicator) (episodeKey, float64, error) {
	defer restoreConsole()
	current := items[startIndex].key
	var shown episodeKey
	var duration float64
	positions := map[episodeKey]float64{current: start}
	urlToKey := make(map[string]episodeKey)
	args := make([]string, 0, len(items)+5)
	for _, item := range items {
		if item.key == current && start > 0 {
			args = append(args, "--{", fmt.Sprintf("--start=%f", start), item.url, "--}")
		} else {
			args = append(args, item.url)
		}
		urlToKey[item.url] = item.key
	}
	ipc := mpvIPCAddress()
	defer os.Remove(ipc)
	args = append(args, "--title="+a.titleName, "--playlist-start="+strconv.Itoa(startIndex), "--prefetch-playlist=no", "--input-ipc-server="+ipc)
	cmd := exec.Command(mpvCommand(), args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = os.Stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return current, start, err
	}
	go func() { done <- cmd.Wait() }()
	conn, err := connectMPV(ipc, done)
	if err != nil {
		return current, start, err
	}
	defer conn.Close()
	if err = sendMPV(conn, "observe_property", 1, "path"); err != nil {
		return current, start, err
	}
	if err = sendMPV(conn, "observe_property", 2, "time-pos"); err != nil {
		return current, start, err
	}
	if err = sendMPV(conn, "observe_property", 3, "duration"); err != nil {
		return current, start, err
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		var event mpvEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.Event == "property-change" && event.Name == "time-pos" {
			var value float64
			if json.Unmarshal(event.Data, &value) == nil {
				if value > 0 {
					positions[current] = value
				}
				if a.ui != nil && shown == current {
					a.ui.drawPlaybackProgress(value, duration)
				}
			}
		}
		if event.Event == "property-change" && event.Name == "duration" {
			if json.Unmarshal(event.Data, &duration) != nil {
				duration = 0
			}
			if a.ui != nil && shown == current {
				a.ui.drawPlaybackProgress(positions[current], duration)
			}
		}
		if event.Event == "property-change" && event.Name == "path" {
			var path string
			if json.Unmarshal(event.Data, &path) == nil {
				if next, ok := urlToKey[path]; ok && next != current {
					updateHistory(a.titleURL, a.titleName, a.translation.Name, current.season, current.episode, positions[current])
					current = next
					duration = 0
					positions[current] = getSavedTime(a.titleURL, a.translation.Name, current.season, current.episode)
				}
			}
		}
		if event.Event == "playback-restart" {
			if len(loading) > 0 && loading[0] != nil {
				loading[0].Stop()
			}
			if shown != current {
				if a.ui != nil {
					a.ui.nowPlaying(a.titleName, fmt.Sprintf("Сезон %d, серия %d", current.season, current.episode), a.translation.Name, quality, true)
				}
				shown = current
				minimizeConsole()
			}
			if a.ui != nil {
				a.ui.drawPlaybackProgress(positions[current], duration)
			}
		}
		if event.Event == "file-loaded" {
			// Rebuild a three-item window around the currently playing file.
			_ = sendMPV(conn, "playlist-clear")
			at := findEpisode(order, current)
			if at > 0 {
				key := order[at-1]
				if url, e := a.resolveEpisodeURL(key, quality, cache); e == nil {
					urlToKey[url] = key
					_ = sendMPV(conn, "loadfile", url, "insert-at", 0, fmt.Sprintf("start=%f", getSavedTime(a.titleURL, a.translation.Name, key.season, key.episode)))
				}
			}
			if at+1 < len(order) {
				key := order[at+1]
				if url, e := a.resolveEpisodeURL(key, quality, cache); e == nil {
					urlToKey[url] = key
					_ = sendMPV(conn, "loadfile", url, "append", -1, fmt.Sprintf("start=%f", getSavedTime(a.titleURL, a.translation.Name, key.season, key.episode)))
				}
			}
		}
		if event.Event == "shutdown" {
			break
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return current, positions[current], err
	}
	runErr := <-done
	if runErr != nil {
		return current, positions[current], runErr
	}
	return current, positions[current], nil
}

func mpvCommand() string { return mpvBinary }
