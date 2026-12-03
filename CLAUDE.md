# CLAUDE.md — platform-state

`platform_state`: jednoplikowy dashboard stanu infrastruktury (terminal + JSON dla widgetu KDE). Właściciel używa go w domu i na służbowym MacBooku, z różnymi konfiguracjami.

## Twarde zasady

1. **Żadnych danych środowiska w repo.** Bez prawdziwych nazw hostów, adresów, domen, kont. W kodzie, testach i README tylko wartości fikcyjne (`proxy1`, `app1`, `web1`, `192.0.2.0/24`, `198.51.100.0/24`, `example.com`). Prawdziwe `config.yml` / `servers.conf` są w `.gitignore` — nie osłabiaj tego.
2. **Tylko biblioteka standardowa Go.** Brak modułów zewnętrznych (YAML = własny parser podzbioru w `yaml.go`).
3. **Jeden statyczny plik, bez instalatora.** `CGO_ENABLED=0`, cele: linux/amd64, linux/arm64, darwin/arm64, darwin/amd64. Żadnych pakietów, `.pkg`, Homebrew, LaunchAgentów — na komputerze służbowym narzędzie nie może figurować jako zainstalowane oprogramowanie. `--update` podmienia wyłącznie bieżący plik (atomowy rename, SHA256 z `SHA256SUMS`).
4. **Zdalnie tylko POSIX sh**: skrypt w `remoteScript` musi działać na bash/dash/BusyBox ash, systemd i OpenRC, bez instalowania czegokolwiek na hostach. Tylko odczyt — żadnych zmian na hostach. Jedna sesja SSH na host (BatchMode).
5. **Format konfiguracji to kontrakt**: nie zmieniaj nazw kluczy bez ścieżki migracji; nieznane klucze są błędem.
6. UI programu i README po polsku (jak w oryginalnym skrypcie bash), komunikaty walidacji konfiguracji mogą być po angielsku.

## Układ

- `yaml.go` — parser podzbioru YAML (kolejność kluczy w `orderKey`).
- `config.go` — schemat, walidacja, `--import-conf` (stary INI `servers.conf`); `example.go` — `--example`.
- `check.go` — wiersze/sekcje, zdalny skrypt (UP/NOW/SVC/DB/MEM/FS/CT/BK/PORT/HTTP), lokalne TCP/HTTP (bez śledzenia przekierowań, dni do końca certyfikatu), `from:` = sprawdzenie z innego hosta przez jego sesję SSH.
- `render.go` — wygląd oryginału (powerline, kolory 256, paski, dwie kolumny, spinner), `--json`.
- `widget.go` + `plasmoid/` — plasmoid Plasma 6 wbudowany przez `embed` (`platform_state widget install|uninstall`; `@COMMAND@`/`@VERSION@` podstawiane przy instalacji); QML: `PlasmoidItem`, `plasma5support` DataSource `executable` → `--json`. Brak qmllint w sesji — zmiany QML testuje właściciel (`plasmoidviewer -a com.github.majqel.platformstate`).
- `update.go` — `--update` z GitHub Releases (token dla prywatnego repo: `$PLATFORM_STATE_TOKEN` / `~/.config/platform-state/token`).

## Testy

```bash
gofmt -l . ; go vet ./... && go test ./...
# end-to-end bez prawdziwych hostów: fałszywy ssh na PATH
printf '#!/bin/sh\ncase "$1" in -G) echo "hostname 127.0.0.1"; exit;; esac\nexec sh -s\n' > /tmp/fk/ssh; chmod +x /tmp/fk/ssh
PATH=/tmp/fk:$PATH go run . -c /tmp/fk/c.yml
```
TUI: `tmux new-session -d -s s -x 130 -y 45 '…'` + `tmux capture-pane -p`.

## Zrzut ekranu w README

`docs/screenshot.png` = `--demo` (zmyślone dane z `demo.go`, tylko wartości fikcyjne). Odtworzenie:
```bash
mkdir -p /tmp/shot && FORCE_COLOR=1 COLUMNS=132 go run . --demo > /tmp/shot/demo.ansi
python3 docs/tools/ansi2html.py /tmp/shot/demo.ansi > /tmp/shot/demo.html   # glify Nerd → zwykłe znaki, końcówki powerline → CSS
python3 docs/tools/shot.py && cp /tmp/shot/screenshot.png docs/              # Playwright + Chrome, skala 2x
```

## Wydania

Tag `v*` → `.github/workflows/release.yml` buduje binarki + `SHA256SUMS` i tworzy release. Tagi robi właściciel.

## Otwarte

- Weryfikacja plasmoidu na żywej Plasma 6.8 (pierwsza wersja pisana bez qmllint).
