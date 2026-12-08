package main

import (
	"path/filepath"
	"testing"
)

func TestDeleteHistoryTitleClearsContinue(t *testing.T) {
	oldHistory, oldPath := appHistory, historyFile
	t.Cleanup(func() { appHistory, historyFile = oldHistory, oldPath })
	historyFile = filepath.Join(t.TempDir(), "history.json")
	appHistory = History{
		Titles:      map[string]*TitleRecord{"one": {TitleName: "One"}, "two": {TitleName: "Two"}},
		LastWatched: &LastWatched{URL: "one"},
	}
	if !deleteHistoryTitle("one") || appHistory.LastWatched != nil || len(appHistory.Titles) != 1 {
		t.Fatalf("удаление не обновило историю: %+v", appHistory)
	}
	loadHistory()
	if _, exists := appHistory.Titles["one"]; exists || appHistory.LastWatched != nil {
		t.Fatalf("удалённый тайтл вернулся после загрузки: %+v", appHistory)
	}
}

func TestVersionComparison(t *testing.T) {
	for _, test := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.3.0", "v0.2.0", true},
		{"v0.2.1", "v0.2.0", true},
		{"v1.0.0", "v0.9.9", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.1.9", "v0.2.0", false},
		{"unexpected", "v0.2.0", false},
	} {
		if got := newerVersion(test.latest, test.current); got != test.want {
			t.Errorf("newerVersion(%q,%q)=%t, want %t", test.latest, test.current, got, test.want)
		}
	}
}
