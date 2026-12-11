package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

const chafaPackageID = "hpjansson.Chafa"

func findChafa() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("CHAFA_PATH")); custom != "" {
		if info, err := os.Stat(custom); err == nil && !info.IsDir() {
			return custom, nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "chafa.exe")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if path, err := exec.LookPath("chafa.exe"); err == nil {
		return path, nil
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidate := filepath.Join(local, "Microsoft", "WinGet", "Links", "chafa.exe")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("chafa.exe не найден")
}

func offerChafa() {
	if os.Getenv("WT_SESSION") == "" || os.Getenv("TMUX") != "" || os.Getenv("NO_COLOR") != "" || !term.IsTerminal(int(os.Stdin.Fd())) {
		return
	}
	if _, err := findChafa(); err == nil {
		return
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	declined := filepath.Join(configDir, "rezka-cli", "chafa-declined")
	if _, err := os.Stat(declined); err == nil {
		return
	}
	fmt.Println("[i] Windows Terminal может показывать обложки через Chafa (Sixel). Это необязательно; без Chafa останется текстовая информация.")
	fmt.Println("[i] Установка через WinGet: пакет hpjansson.Chafa, https://hpjansson.org/chafa/")
	fmt.Print("[?] Установить Chafa? [д/Н]: ")
	answer, _ := reader.ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "д" && answer != "да" && answer != "y" && answer != "yes" {
		_ = os.MkdirAll(filepath.Dir(declined), 0700)
		_ = os.WriteFile(declined, nil, 0600)
		return
	}
	if _, err := exec.LookPath("winget.exe"); err != nil {
		fmt.Println("WinGet не найден. Установите Chafa вручную: https://hpjansson.org/chafa/download/")
		return
	}
	cmd := exec.Command("winget.exe", "install", "--id", chafaPackageID, "--exact", "--source", "winget")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Printf("Не удалось установить Chafa: %v\n", err)
		return
	}
	if _, err := findChafa(); err != nil {
		fmt.Println("Chafa установлен, но пока не найден. Откройте новое окно терминала или укажите CHAFA_PATH.")
	}
}
