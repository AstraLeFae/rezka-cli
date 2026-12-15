package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	hdrezka "github.com/n0madic/go-hdrezka"
)

type screen string

const (
	screenMain         screen = "main"
	screenSearch       screen = "search"
	screenResults      screen = "results"
	screenTranslation  screen = "translation"
	screenSeason       screen = "season"
	screenEpisode      screen = "episode"
	screenSession      screen = "session"
	screenHistoryTitle screen = "history-title"
	screenHistoryVoice screen = "history-voice"
	screenHistoryEp    screen = "history-episode"
)

type app struct {
	client             *hdrezka.HDRezka
	ui                 *terminalUI
	screen             screen
	stack              []screen
	selected           map[screen]int
	query              string
	results            []*hdrezka.CoverItem
	video              *hdrezka.Video
	titleURL           string
	titleName          string
	translation        *hdrezka.Translation
	episodes           hdrezka.Episodes
	season             int
	episode            int
	resumeFrom         string
	lastQuality        string
	episodeFromSession bool
	historyTitle       *TitleRecord
	historyVoice       *TranslationRecord
}

func runApp(client *hdrezka.HDRezka) {
	a := &app{
		client:   client,
		ui:       newTerminalUI(),
		screen:   screenMain,
		selected: make(map[screen]int),
	}
	if client.URL != nil {
		a.ui.notice = "Подключено: " + client.URL.Host
	}
	for {
		var err error
		switch a.screen {
		case screenMain:
			err = a.mainMenu()
		case screenSearch:
			err = a.search()
		case screenResults:
			err = a.searchResults()
		case screenTranslation:
			err = a.chooseTranslation()
		case screenSeason:
			err = a.chooseSeason()
		case screenEpisode:
			err = a.chooseEpisode()
		case screenSession:
			err = a.session()
		case screenHistoryTitle:
			err = a.historyTitles()
		case screenHistoryVoice:
			err = a.historyVoices()
		case screenHistoryEp:
			err = a.historyEpisodes()
		}
		if err != nil {
			if !isInputEnd(err) {
				fmt.Printf("\nОшибка терминала: %v\n", err)
			}
			return
		}
	}
}

func (a *app) push(next screen) {
	a.stack = append(a.stack, a.screen)
	a.screen = next
}

func (a *app) back() {
	if len(a.stack) == 0 {
		a.screen = screenMain
		return
	}
	a.screen = a.stack[len(a.stack)-1]
	a.stack = a.stack[:len(a.stack)-1]
}

func (a *app) choose(title, context string, options []string) (int, bool, error) {
	if a.client != nil {
		a.ui.siteClient = a.client.Client
	}
	a.ui.preview = func(index int) previewPane { return a.previewForScreen(index) }
	defer func() { a.ui.preview = nil; a.ui.stopImage(); a.ui.clearKitten() }()
	index, back, err := a.ui.choose(title, context, options, a.selected[a.screen])
	if err == nil && !back {
		a.selected[a.screen] = index
	}
	return index, back, err
}

func (a *app) posterURL(raw string) string {
	if raw == "" || a.client == nil || a.client.URL == nil {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return a.client.URL.ResolveReference(parsed).String()
}

func (a *app) detailURL(raw string) string {
	if raw == "" || a.client == nil || a.client.URL == nil {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parsed.Scheme = a.client.URL.Scheme
	parsed.Host = a.client.URL.Host
	return parsed.String()
}

func (a *app) videoPreview(title string) previewPane {
	pane := previewPane{Title: title}
	if a.video == nil {
		return pane
	}
	pane.Poster = a.posterURL(a.video.Cover)
	if a.video.TitleOriginal != "" && a.video.TitleOriginal != title {
		pane.Lines = append(pane.Lines, a.video.TitleOriginal)
	}
	if a.video.Year != "" {
		pane.Lines = append(pane.Lines, "Год: "+a.video.Year)
	}
	if len(a.video.Categories) > 0 {
		pane.Lines = append(pane.Lines, "Жанры: "+strings.Join(a.video.Categories, ", "))
	}
	if a.video.RatingIMDB.Score > 0 {
		pane.Lines = append(pane.Lines, fmt.Sprintf("IMDb: %.1f", a.video.RatingIMDB.Score))
	}
	if a.video.Description != "" {
		pane.Lines = append(pane.Lines, "", a.video.Description)
	}
	return pane
}

func (a *app) previewForScreen(index int) previewPane {
	switch a.screen {
	case screenMain:
		panes := []previewPane{
			{Title: "Поиск", Lines: []string{"Введите название и выберите тайтл из списка."}},
			{Title: "История", Lines: []string{fmt.Sprintf("Сохранено тайтлов: %d", len(appHistory.Titles)), "Del удаляет выбранный тайтл после подтверждения."}},
			{Title: "Обновления", Lines: []string{"Установлена версия " + version, "Проверка и установка запускаются вручную."}},
		}
		if appHistory.LastWatched != nil {
			last := appHistory.LastWatched
			name := last.URL
			if title := appHistory.Titles[last.URL]; title != nil {
				name = title.TitleName
			}
			detail := "Фильм"
			if last.Season > 0 {
				detail = fmt.Sprintf("Сезон %d, серия %d", last.Season, last.Episode)
			}
			panes = append(panes, previewPane{Title: "Продолжить", Lines: []string{name, detail}})
		}
		panes = append(panes, previewPane{Title: "Выход", Lines: []string{"Закрыть программу."}})
		if index >= 0 && index < len(panes) {
			return panes[index]
		}
	case screenResults:
		if index >= 0 && index < len(a.results) {
			item := a.results[index]
			pane := previewPane{Title: item.Title, Poster: a.posterURL(item.Cover), DetailURL: a.detailURL(item.URL)}
			if item.Info != "" {
				pane.Lines = append(pane.Lines, item.Info)
			}
			if item.Description != "" {
				pane.Lines = append(pane.Lines, "", item.Description)
			}
			return pane
		}
	case screenHistoryTitle:
		titles := a.sortedHistoryTitles()
		if index >= 0 && index < len(titles) {
			title := titles[index]
			pane := previewPane{Title: title.TitleName, DetailURL: a.detailURL(title.URL), Lines: []string{"Последний просмотр: " + title.LastSeen.Format("02.01.2006 15:04")}}
			for _, voice := range title.Translations {
				if voice != nil {
					pane.Lines = append(pane.Lines, fmt.Sprintf("%s: %d просмотренных", voice.Name, len(voice.Episodes)))
				}
			}
			pane.Lines = append(pane.Lines, "", "Del — удалить из истории")
			return pane
		}
	case screenHistoryVoice, screenHistoryEp:
		if a.historyTitle != nil {
			pane := previewPane{Title: a.historyTitle.TitleName}
			if a.screen == screenHistoryVoice {
				voices := a.sortedHistoryVoices()
				if index >= 0 && index < len(voices) {
					pane.Lines = append(pane.Lines, "Озвучка: "+voices[index].Name, fmt.Sprintf("Сохранено серий: %d", len(voices[index].Episodes)))
				}
			} else if a.historyVoice != nil {
				pane.Lines = append(pane.Lines, "Озвучка: "+a.historyVoice.Name)
				episodes := a.sortedHistoryEpisodes()
				if index >= 0 && index < len(episodes) {
					episode := episodes[index]
					if episode.Season > 0 {
						pane.Lines = append(pane.Lines, fmt.Sprintf("Сезон %d, серия %d", episode.Season, episode.Episode))
					}
					pane.Lines = append(pane.Lines, fmt.Sprintf("Остановка: %d:%02d", int(episode.TimePos)/60, int(episode.TimePos)%60))
				}
			}
			return pane
		}
	case screenTranslation, screenSeason, screenEpisode, screenSession:
		pane := a.videoPreview(a.titleName)
		if a.translation != nil {
			pane.Lines = append([]string{"Озвучка: " + a.translation.Name, ""}, pane.Lines...)
		}
		if a.screen == screenTranslation && a.video != nil && index >= 0 && index < len(a.video.Translation) {
			voice := a.video.Translation[index]
			label := "Выбрана озвучка: " + voice.Name
			if voice.IsPremium {
				label += " · Premium"
			}
			pane.Lines = append([]string{label, ""}, pane.Lines...)
		}
		if a.screen == screenSeason {
			seasons := a.episodes.ListSeasons()
			if index >= 0 && index < len(seasons) {
				pane.Lines = append([]string{fmt.Sprintf("Сезон %d · %d серий", seasons[index], len(a.episodes[seasons[index]])), ""}, pane.Lines...)
			}
		}
		if a.screen == screenEpisode {
			available := a.episodes.ListEpisodes(a.season)
			if index >= 0 && index < len(available) {
				position := getSavedTime(a.titleURL, a.translation.Name, a.season, available[index])
				pane.Lines = append([]string{fmt.Sprintf("Сезон %d, серия %d", a.season, available[index]), fmt.Sprintf("Сохранённая позиция: %d:%02d", int(position)/60, int(position)%60), ""}, pane.Lines...)
			}
		}
		return pane
	}
	return previewPane{Title: "rezka-cli"}
}

func (a *app) mainMenu() error {
	options := []string{"Поиск", "История", "Проверить обновления"}
	if appHistory.LastWatched != nil {
		options = append(options, "Продолжить последний просмотр")
	}
	options = append(options, "Выход")
	index, back, err := a.choose("Главное меню", "↑/↓ для выбора пункта", options)
	if err != nil || back {
		return errQuit
	}
	switch options[index] {
	case "Поиск":
		a.push(screenSearch)
	case "История":
		if len(appHistory.Titles) == 0 {
			a.ui.notice = "История пока пуста."
		} else {
			a.push(screenHistoryTitle)
		}
	case "Проверить обновления":
		return a.checkUpdate()
	case "Продолжить последний просмотр":
		lw := appHistory.LastWatched
		if lw == nil || appHistory.Titles[lw.URL] == nil {
			a.ui.notice = "Последний просмотр не найден в истории."
			break
		}
		if a.loadSession(lw.URL, appHistory.Titles[lw.URL].TitleName, lw.Translation, lw.Season, lw.Episode) {
			a.push(screenSession)
		}
	default:
		return errQuit
	}
	return nil
}

func (a *app) checkUpdate() error {
	return checkUpdateUI(a.ui)
}

func checkUpdateUI(ui *terminalUI) error {
	indicator := ui.startLoading("Проверяю GitHub Releases…")
	release, err := fetchLatestRelease()
	indicator.Stop()
	if err != nil {
		ui.notice = "Не удалось проверить обновления: " + err.Error()
		return nil
	}
	if !newerVersion(release.Tag, version) {
		ui.notice = "Установлена актуальная версия: " + version
		return nil
	}
	asset, err := releaseArchive(release)
	if err != nil {
		ui.notice = err.Error()
		return nil
	}
	ui.preview = func(int) previewPane {
		return previewPane{Title: "Обновление", Lines: []string{"Установлена: " + version, "Доступна: " + release.Tag, "", "Источник: GitHub Releases", "Архив будет проверен по SHA-256 перед заменой файла."}}
	}
	defer func() { ui.preview = nil }()
	choice, back, err := ui.choose("Доступна версия "+release.Tag, "Сейчас: "+version+"  ·  Источник: "+release.URL, []string{"Отмена", "Скачать и установить"}, 0)
	if err != nil || back || choice == 0 {
		return err
	}
	indicator = ui.startLoading("Скачиваю и проверяю архив…")
	archive, err := downloadUpdate(asset)
	indicator.Stop()
	if err != nil {
		ui.notice = "Обновление отменено: " + err.Error()
		return nil
	}
	binary, err := extractBinary(archive)
	if err == nil {
		err = installUpdate(binary)
	}
	if err != nil {
		ui.notice = "Не удалось установить обновление: " + err.Error()
		return nil
	}
	fmt.Printf("\nВерсия %s установлена. Запустите программу снова.\n", release.Tag)
	return errQuit
}

func (a *app) search() error {
	query, back, err := a.ui.askText("Поиск", "Введите название фильма или сериала", a.query)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	a.query = query
	a.ui.loading("Ищу «" + query + "»…")
	results, err := a.client.Search(query, 20)
	if err != nil {
		a.ui.notice = "Ошибка поиска: " + err.Error()
		return nil
	}
	if len(results) == 0 {
		a.ui.notice = "Ничего не найдено. Измените запрос."
		return nil
	}
	a.results = results
	a.selected[screenResults] = 0
	a.push(screenResults)
	return nil
}

func (a *app) searchResults() error {
	options := make([]string, len(a.results))
	for i, result := range a.results {
		options[i] = result.Title
	}
	index, back, err := a.choose("Результаты", "Поиск: "+a.query, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	result := a.results[index]
	if !a.loadVideo(result.URL, result.Title) {
		return nil
	}
	a.selected[screenTranslation] = 0
	a.push(screenTranslation)
	return nil
}

func (a *app) loadVideo(url, title string) bool {
	a.ui.loading("Открываю «" + title + "»…")
	video, err := a.client.GetVideo(url)
	if err != nil {
		a.ui.notice = "Не удалось открыть тайтл: " + err.Error()
		return false
	}
	if video == nil || len(video.Translation) == 0 {
		a.ui.notice = "У тайтла не найдены озвучки."
		return false
	}
	a.video = video
	a.titleURL = url
	a.titleName = title
	return true
}

func (a *app) chooseTranslation() error {
	options := make([]string, len(a.video.Translation))
	for i, translation := range a.video.Translation {
		options[i] = translation.Name
		if translation.IsPremium {
			options[i] += "  · Premium"
		}
	}
	index, back, err := a.choose("Озвучка", a.titleName, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	if a.video.Translation[index].IsPremium {
		a.ui.notice = "Эта озвучка требует Premium. Выберите доступную."
		return nil
	}
	if !a.loadTranslation(a.video.Translation[index]) {
		return nil
	}
	a.resumeFrom = a.translation.Name
	a.enterEpisodeSteps()
	return nil
}

func (a *app) loadTranslation(translation *hdrezka.Translation) bool {
	a.ui.loading("Открываю озвучку…")
	episodes, err := resolveContentEpisodes(a.video.Type, translation.GetEpisodes, func() (*hdrezka.Stream, error) {
		return translation.GetStream()
	})
	if err != nil {
		a.ui.notice = "Не удалось получить серии: " + err.Error()
		return false
	}
	a.translation = translation
	a.episodes = episodes
	return true
}

func (a *app) enterEpisodeSteps() {
	seasons := a.episodes.ListSeasons()
	if len(seasons) == 0 {
		a.season, a.episode = 0, 0
		a.push(screenSession)
		return
	}
	if len(seasons) == 1 {
		a.season = seasons[0]
		a.enterEpisodeOrSession()
		return
	}
	a.selected[screenSeason] = 0
	a.push(screenSeason)
}

func (a *app) enterEpisodeOrSession() {
	available := a.episodes.ListEpisodes(a.season)
	if len(available) == 0 {
		a.ui.notice = fmt.Sprintf("В сезоне %d серии не найдены.", a.season)
		return
	}
	if len(available) == 1 {
		a.episode = available[0]
		a.push(screenSession)
		return
	}
	a.selected[screenEpisode] = 0
	a.push(screenEpisode)
}

func (a *app) chooseSeason() error {
	seasons := a.episodes.ListSeasons()
	options := make([]string, len(seasons))
	for i, season := range seasons {
		options[i] = fmt.Sprintf("Сезон %d  ·  %d серий", season, len(a.episodes[season]))
	}
	index, back, err := a.choose("Сезон", a.titleName+"  ·  "+a.translation.Name, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		if a.screen == screenSession {
			a.episodeFromSession = false
		}
		return nil
	}
	a.season = seasons[index]
	if a.episodeFromSession {
		a.selected[screenEpisode] = 0
		a.push(screenEpisode)
		return nil
	}
	a.enterEpisodeOrSession()
	return nil
}

func (a *app) chooseEpisode() error {
	available := a.episodes.ListEpisodes(a.season)
	options := make([]string, len(available))
	for i, episode := range available {
		options[i] = fmt.Sprintf("Серия %d", episode)
	}
	context := fmt.Sprintf("%s  ·  %s  ·  сезон %d", a.titleName, a.translation.Name, a.season)
	index, back, err := a.choose("Серия", context, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		if a.screen == screenSession {
			a.episodeFromSession = false
		}
		return nil
	}
	a.episode = available[index]
	if a.episodeFromSession {
		a.episodeFromSession = false
		for a.screen != screenSession && len(a.stack) > 0 {
			a.back()
		}
	} else {
		a.push(screenSession)
	}
	return nil
}

func (a *app) session() error {
	position := getSavedTime(a.titleURL, a.translation.Name, a.season, a.episode)
	if position == 0 && a.resumeFrom != a.translation.Name {
		position = getSavedTime(a.titleURL, a.resumeFrom, a.season, a.episode)
	}
	context := a.titleName + "  ·  " + a.translation.Name
	if a.season > 0 {
		context += fmt.Sprintf("  ·  сезон %d, серия %d", a.season, a.episode)
	}
	if position > 0 {
		context += fmt.Sprintf("  ·  продолжить с %d:%02d", int(position)/60, int(position)%60)
	}
	options := []string{"Смотреть"}
	if a.season > 0 {
		options = append(options, "Следующая серия", "Предыдущая серия", "Выбрать серию")
		if len(a.episodes.ListSeasons()) > 1 {
			options = append(options, "Выбрать сезон")
		}
	}
	options = append(options, "Сменить озвучку", "Назад", "Главное меню")
	index, back, err := a.choose("Текущий сеанс", context, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	switch options[index] {
	case "Смотреть":
		return a.watch(position)
	case "Следующая серия":
		a.moveEpisode(1)
	case "Предыдущая серия":
		a.moveEpisode(-1)
	case "Выбрать серию":
		a.episodeFromSession = true
		a.selected[screenEpisode] = 0
		for i, episode := range a.episodes.ListEpisodes(a.season) {
			if episode == a.episode {
				a.selected[screenEpisode] = i
				break
			}
		}
		a.push(screenEpisode)
	case "Выбрать сезон":
		a.episodeFromSession = true
		for i, season := range a.episodes.ListSeasons() {
			if season == a.season {
				a.selected[screenSeason] = i
				break
			}
		}
		a.push(screenSeason)
	case "Сменить озвучку":
		return a.changeVoice()
	case "Назад":
		a.back()
	case "Главное меню":
		a.screen = screenMain
		a.stack = nil
	}
	return nil
}

func (a *app) moveEpisode(direction int) {
	seasons := a.episodes.ListSeasons()
	for si, season := range seasons {
		if season != a.season {
			continue
		}
		available := a.episodes.ListEpisodes(season)
		for ei, episode := range available {
			if episode != a.episode {
				continue
			}
			if direction > 0 && ei+1 < len(available) {
				a.episode = available[ei+1]
				return
			}
			if direction < 0 && ei > 0 {
				a.episode = available[ei-1]
				return
			}
			if direction > 0 && si+1 < len(seasons) {
				a.season = seasons[si+1]
				a.episode = a.episodes.ListEpisodes(a.season)[0]
				return
			}
			if direction < 0 && si > 0 {
				a.season = seasons[si-1]
				previous := a.episodes.ListEpisodes(a.season)
				a.episode = previous[len(previous)-1]
				return
			}
		}
	}
	if direction > 0 {
		a.ui.notice = "Это последняя доступная серия."
	} else {
		a.ui.notice = "Это первая доступная серия."
	}
}

func (a *app) changeVoice() error {
	options := make([]string, len(a.video.Translation))
	selected := 0
	for i, translation := range a.video.Translation {
		options[i] = translation.Name
		if translation.IsPremium {
			options[i] += "  · Premium"
		}
		if translation.Name == a.translation.Name {
			selected = i
		}
	}
	index, back, err := a.ui.choose("Сменить озвучку", a.titleName, options, selected)
	if err != nil || back {
		return err
	}
	chosen := a.video.Translation[index]
	if chosen.IsPremium {
		a.ui.notice = "Эта озвучка требует Premium."
		return nil
	}
	oldSeason, oldEpisode := a.season, a.episode
	oldTranslation, oldEpisodes := a.translation, a.episodes
	if !a.loadTranslation(chosen) {
		return nil
	}
	if len(a.episodes) == 0 {
		if oldSeason > 0 {
			a.translation, a.episodes = oldTranslation, oldEpisodes
			a.ui.notice = "В новой озвучке серии не найдены."
			return nil
		}
		a.season, a.episode = 0, 0
		return nil
	}
	if _, ok := a.episodes[oldSeason][oldEpisode]; ok {
		a.season, a.episode = oldSeason, oldEpisode
		return nil
	}
	a.season = a.episodes.ListSeasons()[0]
	a.episode = a.episodes.ListEpisodes(a.season)[0]
	a.ui.notice = "В новой озвучке прежняя серия недоступна; выбрана первая доступная."
	return nil
}

func (a *app) watch(start float64) error {
	if a.season > 0 {
		return a.watchSeries(start)
	}
	return a.watchOne(start)
}

func (a *app) watchOne(start float64) error {
	a.ui.loading("Запрашиваю поток…")
	var stream *hdrezka.Stream
	var err error
	if a.season > 0 {
		stream, err = a.translation.GetStream(a.season, a.episode)
	} else {
		stream, err = a.translation.GetStream()
	}
	if err != nil {
		a.ui.notice = "Не удалось получить поток: " + err.Error()
		return nil
	}
	if stream == nil || stream.URL == "" {
		a.ui.notice = "Сайт не вернул поток для этой озвучки и серии."
		return nil
	}
	available := parseStreamURLs(stream.URL)
	if len(available) == 0 {
		a.ui.notice = "Не удалось распознать доступные качества."
		return nil
	}
	options := make([]string, len(available))
	defaultIndex := len(available) - 1
	for i, quality := range available {
		options[i] = quality.Quality
		if quality.Quality == "1080p" {
			defaultIndex = i
		}
	}
	index, back, err := a.ui.choose("Качество", a.titleName, options, defaultIndex)
	if err != nil || back {
		return err
	}
	a.lastQuality = available[index].Quality
	indicator := a.ui.startLoading("Запускаю mpv…")
	defer indicator.Stop()
	name := a.titleName
	if a.season > 0 {
		name += fmt.Sprintf(" (S%dE%d)", a.season, a.episode)
	}
	finalTime, err := playMPV(available[index].URL, name, start, indicator, a.ui, a.translation.Name, a.lastQuality)
	if err != nil {
		a.ui.notice = "Ошибка воспроизведения: " + err.Error()
		return nil
	}
	updateHistory(a.titleURL, a.titleName, a.translation.Name, a.season, a.episode, finalTime)
	a.resumeFrom = a.translation.Name
	a.ui.notice = fmt.Sprintf("Прогресс сохранён: %.0f сек.", finalTime)
	return nil
}

func (a *app) sortedHistoryTitles() []*TitleRecord {
	var titles []*TitleRecord
	for _, title := range appHistory.Titles {
		if title != nil {
			titles = append(titles, title)
		}
	}
	sort.Slice(titles, func(i, j int) bool { return titles[i].LastSeen.After(titles[j].LastSeen) })
	return titles
}

func (a *app) historyTitles() error {
	titles := a.sortedHistoryTitles()
	options := make([]string, len(titles))
	for i, title := range titles {
		options[i] = title.TitleName + "  ·  " + title.LastSeen.Format("02.01 15:04")
	}
	index, back, err := a.choose("История", "Del — удалить выбранный тайтл", options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	if a.ui.deleted {
		a.ui.deleted = false
		name := titles[index].TitleName
		confirm, cancelled, err := a.ui.choose("Удалить из истории?", name, []string{"Нет, оставить", "Да, удалить"}, 0)
		if err != nil {
			return err
		}
		if !cancelled && confirm == 1 {
			deleteHistoryTitle(titles[index].URL)
			a.selected[screenHistoryTitle] = 0
			a.ui.notice = "«" + name + "» удалён из истории."
			if len(appHistory.Titles) == 0 {
				a.back()
			}
		}
		return nil
	}
	a.historyTitle = titles[index]
	a.selected[screenHistoryVoice] = 0
	a.push(screenHistoryVoice)
	return nil
}

func (a *app) sortedHistoryVoices() []*TranslationRecord {
	var voices []*TranslationRecord
	for _, voice := range a.historyTitle.Translations {
		if voice != nil {
			voices = append(voices, voice)
		}
	}
	sort.Slice(voices, func(i, j int) bool { return voices[i].LastSeen.After(voices[j].LastSeen) })
	return voices
}

func (a *app) historyVoices() error {
	voices := a.sortedHistoryVoices()
	options := make([]string, len(voices))
	for i, voice := range voices {
		options[i] = voice.Name
	}
	index, back, err := a.choose("История › Озвучка", a.historyTitle.TitleName, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	a.historyVoice = voices[index]
	a.selected[screenHistoryEp] = 0
	a.push(screenHistoryEp)
	return nil
}

func (a *app) sortedHistoryEpisodes() []*EpisodeRecord {
	var episodes []*EpisodeRecord
	for _, episode := range a.historyVoice.Episodes {
		if episode != nil {
			episodes = append(episodes, episode)
		}
	}
	sort.Slice(episodes, func(i, j int) bool { return episodes[i].LastSeen.After(episodes[j].LastSeen) })
	return episodes
}

func (a *app) historyEpisodes() error {
	episodes := a.sortedHistoryEpisodes()
	options := make([]string, len(episodes))
	for i, episode := range episodes {
		if episode.Season > 0 {
			options[i] = fmt.Sprintf("Сезон %d, серия %d", episode.Season, episode.Episode)
		} else {
			options[i] = "Фильм"
		}
		options[i] += fmt.Sprintf("  ·  остановка %d:%02d", int(episode.TimePos)/60, int(episode.TimePos)%60)
	}
	index, back, err := a.choose("История › Серия", a.historyTitle.TitleName+"  ·  "+a.historyVoice.Name, options)
	if err != nil {
		return err
	}
	if back {
		a.back()
		return nil
	}
	episode := episodes[index]
	if a.loadSession(a.historyTitle.URL, a.historyTitle.TitleName, a.historyVoice.Name, episode.Season, episode.Episode) {
		a.push(screenSession)
	}
	return nil
}

func (a *app) loadSession(url, title, voice string, season, episode int) bool {
	if !a.loadVideo(url, title) {
		return false
	}
	var selected *hdrezka.Translation
	for _, translation := range a.video.Translation {
		if translation.Name == voice {
			selected = translation
			break
		}
	}
	if selected == nil {
		selected = a.video.Translation[0]
		a.ui.notice = "Сохранённая озвучка исчезла; выбрана первая доступная."
	}
	if selected.IsPremium {
		a.ui.notice = "Сохранённая озвучка требует Premium. На экране сеанса можно сменить озвучку."
	}
	if !a.loadTranslation(selected) {
		return false
	}
	if season > 0 && len(a.episodes) == 0 {
		a.ui.notice = "Для сохранённого сериала список серий сейчас недоступен."
		return false
	}
	a.resumeFrom = voice
	a.season, a.episode = season, episode
	if len(a.episodes) == 0 {
		a.season, a.episode = 0, 0
	} else if _, ok := a.episodes[season][episode]; !ok {
		a.season = a.episodes.ListSeasons()[0]
		a.episode = a.episodes.ListEpisodes(a.season)[0]
		a.ui.notice = "Сохранённая серия недоступна; выбрана первая доступная."
	}
	return true
}
