package main

import (
	"errors"

	hdrezka "github.com/n0madic/go-hdrezka"
)

// resolveContentEpisodes distinguishes standalone videos from episodic titles.
// The site's get_episodes endpoint rejects movie translators even when get_movie works.
func resolveContentEpisodes(kind hdrezka.Genre, getEpisodes func() (hdrezka.Episodes, error), getMovieStream func() (*hdrezka.Stream, error)) (hdrezka.Episodes, error) {
	if kind == hdrezka.Films {
		return hdrezka.Episodes{}, nil
	}
	episodes, err := getEpisodes()
	if err == nil && len(episodes) > 0 {
		return episodes, nil
	}
	if kind != hdrezka.Series {
		stream, streamErr := getMovieStream()
		if streamErr == nil && stream != nil && stream.URL != "" {
			return hdrezka.Episodes{}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("для этой озвучки серии не найдены")
}
