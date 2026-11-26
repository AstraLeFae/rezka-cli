package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const mpvPackageID = "mpv-player.mpv-CI.MSVC"
const mpvInstallPage = "https://mpv.io/installation/"

var mpvBinary string
var reader = bufio.NewReader(os.Stdin)

func findMPV() string {
	if custom := strings.TrimSpace(os.Getenv("MPV_PATH")); custom != "" {
		if info, err := os.Stat(custom); err == nil && !info.IsDir() {
			return custom
		}
	}

	if exe, err := os.Executable(); err == nil {
		folder := filepath.Dir(exe)
		for _, candidate := range []string{
			filepath.Join(folder, "mpv.exe"),
			filepath.Join(folder, "mpv", "mpv.exe"),
		} {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
	}

	for _, name := range []string{"mpv.exe", "mpv"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}

	// WinGet может добавить свой каталог ссылок в PATH только для новых окон консоли.
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidate := filepath.Join(localAppData, "Microsoft", "WinGet", "Links", "mpv.exe")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func ensureMPV() bool {
	if mpvBinary = findMPV(); mpvBinary != "" {
		fmt.Printf("[✓] Найден mpv: %s\n", mpvBinary)
		return true
	}

	fmt.Println("[!] Для просмотра нужен mpv — бесплатный видеоплеер с открытым исходным кодом.")
	fmt.Println("Программа может скачать и установить сборку проекта mpv через Windows Package Manager (WinGet).")
	fmt.Println("Источник пакета: mpv-player.mpv-CI.MSVC; страница проекта: " + mpvInstallPage)
	if _, err := exec.LookPath("winget.exe"); err != nil {
		fmt.Println("WinGet не найден. Установите mpv вручную, затем запустите программу снова:")
		fmt.Println(mpvInstallPage)
		return false
	}

	fmt.Print("[?] Скачать и установить mpv сейчас? [д/Н]: ")
	answer, _ := reader.ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "д" && answer != "да" && answer != "y" && answer != "yes" {
		fmt.Println("Установка отменена. Без mpv просмотр недоступен.")
		return false
	}

	cmd := exec.Command("winget.exe", "install", "--id", mpvPackageID, "--exact", "--source", "winget")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Printf("Не удалось установить mpv через WinGet: %v\n", err)
		fmt.Println("Установите mpv вручную: " + mpvInstallPage)
		return false
	}
	if mpvBinary = findMPV(); mpvBinary == "" {
		fmt.Println("Установка завершилась, но mpv.exe пока не найден.")
		fmt.Println("Откройте новое окно консоли и запустите программу снова. Можно также задать MPV_PATH с полным путём к mpv.exe.")
		return false
	}
	fmt.Printf("[✓] mpv установлен: %s\n", mpvBinary)
	return true
}
