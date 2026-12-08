package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var version = "v0.3.0"

const latestReleaseURL = "https://api.github.com/repos/AstraLeFae/rezka-cli/releases/latest"
const maxArchiveSize = 100 << 20

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Hash string `json:"digest"`
}

type githubRelease struct {
	Tag    string         `json:"tag_name"`
	URL    string         `json:"html_url"`
	Assets []releaseAsset `json:"assets"`
}

func versionParts(tag string) ([3]int, bool) {
	var result [3]int
	tag = strings.TrimPrefix(tag, "v")
	parts := strings.Split(tag, ".")
	if len(parts) != 3 {
		return result, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return result, false
		}
		result[i] = n
	}
	return result, true
}

func newerVersion(latest, current string) bool {
	l, okL := versionParts(latest)
	c, okC := versionParts(current)
	if !okL || !okC {
		return false
	}
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

var updateClient = &http.Client{Timeout: 45 * time.Second}

func fetchLatestRelease() (githubRelease, error) {
	var release githubRelease
	req, err := http.NewRequest(http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "rezka-cli/"+version)
	resp, err := updateClient.Do(req)
	if err != nil {
		return release, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release, fmt.Errorf("GitHub ответил %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return release, err
	}
	if _, ok := versionParts(release.Tag); !ok {
		return release, errors.New("неожиданный номер версии в релизе")
	}
	return release, nil
}

func releaseArchive(release githubRelease) (releaseAsset, error) {
	want := "rezka-cli-linux-amd64.tar.gz"
	if runtime.GOOS == "windows" {
		want = "rezka-cli-windows-amd64.zip"
	}
	if runtime.GOARCH != "amd64" || (runtime.GOOS != "linux" && runtime.GOOS != "windows") {
		return releaseAsset{}, errors.New("для этой платформы готовая сборка недоступна")
	}
	for _, asset := range release.Assets {
		if asset.Name == want && strings.HasPrefix(asset.URL, "https://github.com/AstraLeFae/rezka-cli/releases/download/") && strings.HasPrefix(asset.Hash, "sha256:") {
			return asset, nil
		}
	}
	return releaseAsset{}, errors.New("архив для этой системы или его SHA-256 не найден в релизе")
}

func downloadUpdate(asset releaseAsset) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, asset.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "rezka-cli/"+version)
	resp, err := updateClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("архив: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxArchiveSize {
		return nil, errors.New("архив слишком большой")
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimPrefix(asset.Hash, "sha256:")) {
		return nil, errors.New("контрольная сумма архива не совпала")
	}
	return data, nil
}

func extractBinary(archive []byte) ([]byte, error) {
	if runtime.GOOS == "windows" {
		reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, file := range reader.File {
			if file.Name == "rezka-cli.exe" {
				stream, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer stream.Close()
				return io.ReadAll(io.LimitReader(stream, maxArchiveSize))
			}
		}
	} else {
		compressed, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return nil, err
		}
		defer compressed.Close()
		reader := tar.NewReader(compressed)
		for {
			header, err := reader.Next()
			if err != nil {
				break
			}
			if header.Name == "rezka-cli" && header.Typeflag == tar.TypeReg && header.Size <= maxArchiveSize {
				return io.ReadAll(io.LimitReader(reader, maxArchiveSize))
			}
		}
	}
	return nil, errors.New("исполняемый файл не найден в архиве")
}

func installUpdate(binary []byte) error {
	current, err := os.Executable()
	if err != nil {
		return err
	}
	current, err = filepath.EvalSymlinks(current)
	if err != nil {
		return err
	}
	want := "rezka-cli"
	if runtime.GOOS == "windows" {
		want += ".exe"
	}
	if filepath.Base(current) != want {
		return errors.New("обновление доступно только для готового файла " + want + "; при go run скачайте релиз вручную")
	}
	staged := current + ".new"
	if err := os.WriteFile(staged, binary, 0755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return scheduleWindowsReplace(current, staged)
	}
	backup := current + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(current, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, current); err != nil {
		_ = os.Rename(backup, current)
		return err
	}
	return nil
}

func scheduleWindowsReplace(current, staged string) error {
	script, err := os.CreateTemp("", "rezka-cli-update-*.ps1")
	if err != nil {
		return err
	}
	defer script.Close()
	code := `param([int]$TargetPid,[string]$Current,[string]$Staged)
while (Get-Process -Id $TargetPid -ErrorAction SilentlyContinue) { Start-Sleep -Milliseconds 250 }
Move-Item -LiteralPath $Staged -Destination $Current -Force
Remove-Item -LiteralPath $MyInvocation.MyCommand.Path -Force
`
	if _, err := script.WriteString(code); err != nil {
		return err
	}
	if err := script.Close(); err != nil {
		return err
	}
	return exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", script.Name(), strconv.Itoa(os.Getpid()), current, staged).Start()
}
