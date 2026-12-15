package main

import (
	"errors"
	"testing"

	hdrezka "github.com/n0madic/go-hdrezka"
)

func TestResolveContentEpisodes(t *testing.T) {
	lookupErr := errors.New("озвучка не найдена")
	series := hdrezka.Episodes{1: map[int]*hdrezka.Stream{1: {}}}
	tests := []struct {
		name             string
		kind             hdrezka.Genre
		episodes         hdrezka.Episodes
		episodesErr      error
		movieURL         string
		wantMovie        bool
		wantErr          bool
		wantEpisodeCalls int
		wantMovieCalls   int
	}{
		{name: "film skips episode endpoint", kind: hdrezka.Films, wantMovie: true},
		{name: "series retains episodes", kind: hdrezka.Series, episodes: series, wantEpisodeCalls: 1},
		{name: "anime film probes movie stream", kind: hdrezka.Anime, episodesErr: lookupErr, movieURL: "https://example.test/video", wantMovie: true, wantEpisodeCalls: 1, wantMovieCalls: 1},
		{name: "cartoon film with empty list", kind: hdrezka.Cartoons, movieURL: "https://example.test/video", wantMovie: true, wantEpisodeCalls: 1, wantMovieCalls: 1},
		{name: "series error is preserved", kind: hdrezka.Series, episodesErr: lookupErr, wantErr: true, wantEpisodeCalls: 1},
		{name: "unplayable anime retains episode error", kind: hdrezka.Anime, episodesErr: lookupErr, wantErr: true, wantEpisodeCalls: 1, wantMovieCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			episodeCalls, movieCalls := 0, 0
			got, err := resolveContentEpisodes(tt.kind, func() (hdrezka.Episodes, error) {
				episodeCalls++
				return tt.episodes, tt.episodesErr
			}, func() (*hdrezka.Stream, error) {
				movieCalls++
				return &hdrezka.Stream{URL: tt.movieURL}, nil
			})
			if (err != nil) != tt.wantErr || (err == nil && (len(got) == 0) != tt.wantMovie) {
				t.Fatalf("episodes=%v err=%v", got, err)
			}
			if episodeCalls != tt.wantEpisodeCalls || movieCalls != tt.wantMovieCalls {
				t.Fatalf("calls: episodes=%d movie=%d", episodeCalls, movieCalls)
			}
		})
	}
}
