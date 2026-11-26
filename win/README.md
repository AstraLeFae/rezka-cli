# rezka-cli для Windows

Готовый файл: `rezka-cli.exe` (Windows x64). Go для запуска не нужен.

## Запуск

Откройте PowerShell или Windows Terminal в этой папке и выполните:

```powershell
.\rezka-cli.exe
```

Для просмотра нужен [mpv](https://mpv.io/installation/) — бесплатный плеер с открытым исходным кодом. Если `mpv.exe` не найден, программа объяснит, что будет установлено, и спросит согласие. После ответа «да» она запустит WinGet для пакета `mpv-player.mpv-CI.MSVC`, который берёт portable-сборку из релизов проекта mpv. Соглашения WinGet, если появятся, нужно подтвердить самостоятельно. Без согласия ничего не скачивается.

Если WinGet не установлен, скачайте mpv со страницы выше и положите `mpv.exe` рядом с `rezka-cli.exe` либо добавьте его в `PATH`. Можно задать переменную `MPV_PATH` с полным путём к `mpv.exe`. Если после установки через WinGet программа ещё не видит плеер, откройте новое окно консоли и запустите её повторно.

История хранится в `%APPDATA%\rezka-cli\history.json`. При первом запуске из папки `win` программа подхватит `history.json` из родительской папки проекта, если он есть.

## Сборка из исходников

Нужен Go версии, указанной в `go.mod`. В папке `win` выполните:

```powershell
go build -o rezka-cli.exe .
```

Пакет WinGet: [манифест Microsoft](https://github.com/microsoft/winget-pkgs/blob/master/manifests/m/mpv-player/mpv-CI/MSVC/0.42.0/mpv-player.mpv-CI.MSVC.installer.yaml). Команда установки использует точный идентификатор пакета и источник `winget`.
