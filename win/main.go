package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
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
var reader = bufio.NewReader(os.Stdin)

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

func playMPV(streamURL, title string, startTime float64) (float64, error) {
	fmt.Printf("[►] Запускаю MPV... (Продолжаем с %.1f сек)\n", startTime)

	cmd := exec.Command(mpvBinary, streamURL,
		"--title="+title,
		fmt.Sprintf("--start=%f", startTime),
		"--term-status-msg=MPV_EXIT_TIME=${=time-pos}",
	)

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return startTime, fmt.Errorf("mpv не смог воспроизвести видео: %w", err)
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

func processPlayback(client *hdrezka.HDRezka, targetURL, titleName, transName string, season, episode int) {
	video, err := client.GetVideo(targetURL)
	if err != nil {
		if strings.Contains(err.Error(), "video ID not found") {
			log.Print("Сайт вернул проверку «Проверяем, что вы не бот!» вместо страницы видео. CLI не может получить поток через текущую библиотеку.")
		} else {
			log.Printf("Не удалось открыть страницу: %v", err)
		}
		return
	}
	if len(video.Translation) == 0 {
		log.Printf("Озвучки не найдены: сайт мог вернуть страницу защиты или изменить разметку")
		return
	}

	var activeTrans *hdrezka.Translation
	for _, t := range video.Translation {
		if t.Name == transName || (transName == "" && t.Name == video.Translation[0].Name) {
			activeTrans = t
			break
		}
	}
	if activeTrans == nil {
		activeTrans = video.Translation[0]
	}
	if activeTrans.IsPremium {
		var alternatives []*hdrezka.Translation
		for _, t := range video.Translation {
			if !t.IsPremium {
				alternatives = append(alternatives, t)
			}
		}
		if len(alternatives) == 0 {
			log.Printf("Озвучка «%s» требует Premium; доступных альтернатив не найдено", activeTrans.Name)
			return
		}
		fmt.Printf("[!] Озвучка «%s» требует Premium. Доступные варианты:\n", activeTrans.Name)
		for i, t := range alternatives {
			fmt.Printf("  %d) %s\n", i+1, t.Name)
		}
		fmt.Print("[?] Выбери озвучку (1, 0 для отмены): ")
		choice, _ := reader.ReadString('\n')
		choice = strings.TrimSpace(choice)
		if choice == "0" {
			return
		}
		n, err := strconv.Atoi(choice)
		if choice == "" || err != nil || n < 1 || n > len(alternatives) {
			n = 1
		}
		activeTrans = alternatives[n-1]
	}
	fmt.Printf("[>] Выбрана озвучка: %s\n", activeTrans.Name)

	var rawStreamURL string

	if season > 0 {
		fmt.Printf("[!] Запрашиваю поток для %d сезона, %d серии...\n", season, episode)
		stream, err := activeTrans.GetStream(season, episode)
		if err != nil {
			log.Printf("Не удалось получить серию: %v", err)
			return
		}
		rawStreamURL = stream.URL
	} else {
		fmt.Println("[!] Запрашиваю поток для фильма...")
		stream, err := activeTrans.GetStream()
		if err != nil {
			log.Printf("Не удалось получить фильм: %v", err)
			return
		}
		rawStreamURL = stream.URL
	}
	if rawStreamURL == "" {
		log.Print("Сайт не вернул ссылку на поток. Возможна истёкшая сессия или ограничение доступа к выбранной озвучке.")
		return
	}

	availableStreams := parseStreamURLs(rawStreamURL)
	if len(availableStreams) == 0 {
		log.Fatalf("Потоки не найдены.")
	}

	fmt.Println("\nДоступное качество:")
	defaultQ := len(availableStreams)
	for i, s := range availableStreams {
		fmt.Printf("  %d) %s\n", i+1, s.Quality)
		if s.Quality == "1080p" {
			defaultQ = i + 1
		}
	}

	fmt.Printf("\n[?] Выбери качество (по умолчанию %s): ", availableStreams[defaultQ-1].Quality)
	qStr, _ := reader.ReadString('\n')
	qStr = strings.TrimSpace(qStr)
	if q, err := strconv.Atoi(qStr); err == nil && q > 0 && q <= len(availableStreams) {
		defaultQ = q
	}

	savedTime := getSavedTime(targetURL, activeTrans.Name, season, episode)
	if savedTime == 0 && activeTrans.Name != transName {
		savedTime = getSavedTime(targetURL, transName, season, episode)
	}
	finalTime, err := playMPV(availableStreams[defaultQ-1].URL, titleName, savedTime)
	if err != nil {
		log.Print(err)
		return
	}

	updateHistory(targetURL, titleName, activeTrans.Name, season, episode, finalTime)
	fmt.Printf("\n[✓] Прогресс сохранен: %.1f сек\n", finalTime)
}

func menuSearch(client *hdrezka.HDRezka) {
	fmt.Print("\n[?] Введи название: ")
	query, _ := reader.ReadString('\n')
	query = strings.TrimSpace(query)
	if query == "" {
		return
	}

	results, err := client.Search(query, 5)
	if err != nil || len(results) == 0 {
		fmt.Println("Ничего не найдено.")
		return
	}

	for i, res := range results {
		fmt.Printf("  %d) %s\n", i+1, res.Title)
	}
	fmt.Print("[?] Выбери тайтл (1): ")
	cStr, _ := reader.ReadString('\n')
	c, _ := strconv.Atoi(strings.TrimSpace(cStr))
	if c < 1 || c > len(results) {
		c = 1
	}

	targetURL := results[c-1].URL
	titleName := results[c-1].Title
	video, err := client.GetVideo(targetURL)
	if err != nil || len(video.Translation) == 0 {
		fmt.Printf("Не удалось открыть тайтл: %v\n", err)
		return
	}

	for i, trans := range video.Translation {
		fmt.Printf("  %d) %s\n", i+1, trans.Name)
	}
	fmt.Print("[?] Выбери озвучку (1): ")
	tStr, _ := reader.ReadString('\n')
	tc, _ := strconv.Atoi(strings.TrimSpace(tStr))
	if tc < 1 || tc > len(video.Translation) {
		tc = 1
	}
	selectedTrans := video.Translation[tc-1]
	if selectedTrans.IsPremium {
		fmt.Printf("[!] Озвучка «%s» требует Premium. Выбери другую озвучку из списка выше: ", selectedTrans.Name)
		otherStr, _ := reader.ReadString('\n')
		other, err := strconv.Atoi(strings.TrimSpace(otherStr))
		if err != nil || other < 1 || other > len(video.Translation) || video.Translation[other-1].IsPremium {
			fmt.Println("Доступная озвучка не выбрана.")
			return
		}
		selectedTrans = video.Translation[other-1]
	}
	transName := selectedTrans.Name

	episodes, err := selectedTrans.GetEpisodes()
	if err != nil {
		fmt.Printf("Не удалось получить серии: %v\n", err)
		return
	}
	season, episode := 0, 0
	if len(episodes) > 0 {
		seasons := episodes.ListSeasons()
		fmt.Printf("\n[i] Номера сезонов: %v\n", seasons)
		fmt.Printf("[?] Введи номер сезона (%d): ", seasons[0])
		sStr, _ := reader.ReadString('\n')
		sStr = strings.TrimSpace(sStr)
		season = seasons[0]
		if sStr != "" {
			season, err = strconv.Atoi(sStr)
			if err != nil {
				fmt.Println("Некорректный номер сезона.")
				return
			}
		}
		if _, ok := episodes[season]; !ok {
			fmt.Printf("Сезон %d недоступен. Доступные номера: %v\n", season, seasons)
			return
		}
		availableEpisodes := episodes.ListEpisodes(season)
		if len(availableEpisodes) == 0 {
			fmt.Printf("Для сезона %d серии не найдены.\n", season)
			return
		}
		fmt.Printf("[i] Серии сезона %d: %v\n", season, availableEpisodes)
		fmt.Printf("[?] Введи номер серии (%d): ", availableEpisodes[0])
		eStr, _ := reader.ReadString('\n')
		eStr = strings.TrimSpace(eStr)
		episode = availableEpisodes[0]
		if eStr != "" {
			episode, err = strconv.Atoi(eStr)
			if err != nil {
				fmt.Println("Некорректный номер серии.")
				return
			}
		}
		if _, ok := episodes[season][episode]; !ok {
			fmt.Printf("Серия %d недоступна. Доступные номера: %v\n", episode, availableEpisodes)
			return
		}
	}
	processPlayback(client, targetURL, titleName, transName, season, episode)
}

func menuHistory(client *hdrezka.HDRezka) {
	if len(appHistory.Titles) == 0 {
		fmt.Println("История пуста.")
		return
	}

	var titles []*TitleRecord
	for _, t := range appHistory.Titles {
		titles = append(titles, t)
	}
	sort.Slice(titles, func(i, j int) bool { return titles[i].LastSeen.After(titles[j].LastSeen) })

	fmt.Println("\n--- ИСТОРИЯ ---")
	for i, t := range titles {
		fmt.Printf("  %d) %s (Посл. просмотр: %s)\n", i+1, t.TitleName, t.LastSeen.Format("02.01 15:04"))
	}
	fmt.Print("[?] Выбери тайтл (0 для выхода): ")
	cStr, _ := reader.ReadString('\n')
	c, _ := strconv.Atoi(strings.TrimSpace(cStr))
	if c < 1 || c > len(titles) {
		return
	}

	selectedTitle := titles[c-1]

	var trans []*TranslationRecord
	for _, t := range selectedTitle.Translations {
		trans = append(trans, t)
	}
	sort.Slice(trans, func(i, j int) bool { return trans[i].LastSeen.After(trans[j].LastSeen) })

	fmt.Println("\nОзвучки:")
	for i, t := range trans {
		fmt.Printf("  %d) %s\n", i+1, t.Name)
	}
	fmt.Print("[?] Выбери озвучку (1): ")
	tcStr, _ := reader.ReadString('\n')
	tc, _ := strconv.Atoi(strings.TrimSpace(tcStr))
	if tc < 1 || tc > len(trans) {
		tc = 1
	}
	selectedTrans := trans[tc-1]

	var eps []*EpisodeRecord
	for _, e := range selectedTrans.Episodes {
		eps = append(eps, e)
	}
	sort.Slice(eps, func(i, j int) bool { return eps[i].LastSeen.After(eps[j].LastSeen) })

	fmt.Println("\nПросмотренные серии:")
	for i, e := range eps {
		fmt.Printf("  %d) Сезон %d, Серия %d (Остановка: %.0f сек)\n", i+1, e.Season, e.Episode, e.TimePos)
	}
	fmt.Print("[?] Выбери серию для запуска (1): ")
	ecStr, _ := reader.ReadString('\n')
	ec, _ := strconv.Atoi(strings.TrimSpace(ecStr))
	if ec < 1 || ec > len(eps) {
		ec = 1
	}
	selectedEp := eps[ec-1]

	processPlayback(client, selectedTitle.URL, selectedTitle.TitleName, selectedTrans.Name, selectedEp.Season, selectedEp.Episode)
}

func main() {
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatalf("Не удалось найти папку настроек пользователя: %v", err)
	}
	historyFile = filepath.Join(configDir, "rezka-cli", "history.json")
	loadHistory()
	if !ensureMPV() {
		return
	}

	client := hdrezka.New().WithAntiBotSolver(true)
	mirrors := []string{"https://hdrezka-home.tv", "https://hdrezka.ag", "https://rezka.ag", "https://hdrzk.org"}
	if custom := os.Getenv("REZKA_URL"); custom != "" {
		parsedURL, err := url.Parse(custom)
		if err != nil || parsedURL.Scheme != "https" || parsedURL.Host == "" {
			log.Fatal("REZKA_URL должен быть полным HTTPS-адресом")
		}
		mirrors = append([]string{custom}, mirrors...)
	}
	if err := client.WithMirrors(mirrors...).Init(); err != nil {
		log.Fatalf("Не удалось подключиться к сайту: %v", err)
	}
	fmt.Printf("[✓] Подключено: %s\n", client.URL.String())

	for {
		fmt.Println("\n=== ГЛАВНОЕ МЕНЮ ===")
		fmt.Println("1. Поиск")
		fmt.Println("2. История")
		if appHistory.LastWatched != nil {
			fmt.Println("3. Продолжить последний просмотр")
		}
		fmt.Println("0. Выход")
		fmt.Print("[>] Выбор: ")

		choiceStr, _ := reader.ReadString('\n')
		switch strings.TrimSpace(choiceStr) {
		case "1":
			menuSearch(client)
		case "2":
			menuHistory(client)
		case "3":
			if appHistory.LastWatched != nil {
				lw := appHistory.LastWatched
				title := appHistory.Titles[lw.URL].TitleName
				processPlayback(client, lw.URL, title, lw.Translation, lw.Season, lw.Episode)
			}
		case "0":
			return
		}
	}
}
