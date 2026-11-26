package main

import (
	"bufio"
	"strings"
	"testing"

	hdrezka "github.com/n0madic/go-hdrezka"
)

func sampleEpisodes() hdrezka.Episodes {
	return hdrezka.Episodes{
		2: {1: &hdrezka.Stream{}, 2: &hdrezka.Stream{}},
		3: {1: &hdrezka.Stream{}},
	}
}

func TestMoveEpisodeAcrossSeasons(t *testing.T) {
	a := &app{ui: &terminalUI{}, episodes: sampleEpisodes(), season: 2, episode: 2}
	a.moveEpisode(1)
	if a.season != 3 || a.episode != 1 {
		t.Fatalf("следующая серия: получили S%dE%d", a.season, a.episode)
	}
	a.moveEpisode(-1)
	if a.season != 2 || a.episode != 2 {
		t.Fatalf("предыдущая серия: получили S%dE%d", a.season, a.episode)
	}
}

func TestOneSeasonSkipsSeasonScreen(t *testing.T) {
	a := &app{
		screen: screenTranslation, selected: make(map[screen]int),
		episodes: hdrezka.Episodes{2: {1: &hdrezka.Stream{}, 2: &hdrezka.Stream{}}},
	}
	a.enterEpisodeSteps()
	if a.screen != screenEpisode || a.season != 2 {
		t.Fatalf("ожидался выбор серии сезона 2, получили экран %s и сезон %d", a.screen, a.season)
	}

	a.screen, a.stack = screenTranslation, nil
	a.episodes = hdrezka.Episodes{2: {1: &hdrezka.Stream{}}}
	a.enterEpisodeSteps()
	if a.screen != screenSession || a.season != 2 || a.episode != 1 {
		t.Fatalf("единственная серия должна открывать сеанс, получили %s S%dE%d", a.screen, a.season, a.episode)
	}
}

func TestChooseEpisodeFromSessionReturnsToSameScreen(t *testing.T) {
	appHistory = History{Titles: make(map[string]*TitleRecord)}
	a := &app{
		ui:     &terminalUI{input: bufio.NewReader(strings.NewReader("4\n2\n"))},
		screen: screenSession, stack: []screen{screenMain}, selected: make(map[screen]int),
		titleName: "Тест", titleURL: "test", translation: &hdrezka.Translation{Name: "Озвучка"},
		episodes: hdrezka.Episodes{2: {1: &hdrezka.Stream{}, 2: &hdrezka.Stream{}}},
		season:   2, episode: 1,
	}
	if err := a.session(); err != nil {
		t.Fatal(err)
	}
	if a.screen != screenEpisode {
		t.Fatalf("ожидался экран выбора серии, получили %s", a.screen)
	}
	if err := a.chooseEpisode(); err != nil {
		t.Fatal(err)
	}
	if a.screen != screenSession || a.episode != 2 || len(a.stack) != 1 {
		t.Fatalf("ожидался исходный сеанс с серией 2; экран=%s серия=%d стек=%v", a.screen, a.episode, a.stack)
	}
}

func TestChooseOtherSeasonFromSession(t *testing.T) {
	appHistory = History{Titles: make(map[string]*TitleRecord)}
	a := &app{
		ui:     &terminalUI{input: bufio.NewReader(strings.NewReader("5\n2\n1\n"))},
		screen: screenSession, stack: []screen{screenMain}, selected: make(map[screen]int),
		titleName: "Тест", titleURL: "test", translation: &hdrezka.Translation{Name: "Озвучка"},
		episodes: sampleEpisodes(), season: 2, episode: 1,
	}
	if err := a.session(); err != nil {
		t.Fatal(err)
	}
	if a.screen != screenSeason {
		t.Fatalf("ожидался экран сезонов, получили %s", a.screen)
	}
	if err := a.chooseSeason(); err != nil {
		t.Fatal(err)
	}
	if a.screen != screenEpisode || a.season != 3 {
		t.Fatalf("ожидался экран серий сезона 3, получили %s S%d", a.screen, a.season)
	}
	if err := a.chooseEpisode(); err != nil {
		t.Fatal(err)
	}
	if a.screen != screenSession || a.season != 3 || a.episode != 1 || len(a.stack) != 1 {
		t.Fatalf("ожидался исходный сеанс с S3E1; экран=%s S%dE%d стек=%v", a.screen, a.season, a.episode, a.stack)
	}
}
