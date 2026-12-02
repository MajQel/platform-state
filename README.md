# platform_state

Stan infrastruktury w jednym ekranie: serwery, porty, strony (kody HTTP i certyfikaty TLS), usługi, kontenery, bazy danych, RAM, dyski i wiek backupów. Jeden plik wykonywalny, bez zależności, Linux i macOS.

```
  INFRASTRUCTURE DASHBOARD
  2026-12-02 21:45:15  ·  3 hostów  ·  21 sprawdzeń

▌ SERWERY                                          ▌ USŁUGI (porty)
  ✔ VM1 - PROXY                 Online               ✔ Web:8080 @ VM2 - APP        Reachable
  ✔ VM2 - APP                   Online               ✔ Api:6701 @ VM2 - APP (z VM1 Reachable
  ✘ VPS - EDGE                  Offline / brak SSH   ✘ DNS:53 @ VM1 - PROXY        Unreachable
  ...
▌ PODSUMOWANIE
  SĄ PROBLEMY — OK: 18  WARN: 2  FAIL: 3  (2s)
```

## Instalacja

Gotowe pliki są w [Releases](../../releases): `platform_state-linux-amd64`, `-linux-arm64`, `-darwin-arm64` (Apple Silicon), `-darwin-amd64`. Pobranie wersji dla bieżącego systemu (Linux i macOS, też bash 3.2):

```bash
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m); case $arch in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
mkdir -p ~/.local/bin
curl -fsSL -o ~/.local/bin/platform_state \
  "https://github.com/MajQel/platform-state/releases/latest/download/platform_state-$os-$arch"
chmod +x ~/.local/bin/platform_state
```

(`~/.local/bin` musi być w `PATH`.) Z kodu: `make install` (Go 1.22+).

**Bez „instalowania”:** to jeden plik w katalogu domowym — bez pakietu, instalatora, Homebrew, wpisu w /Applications ani usług w tle. Nie pojawia się więc na listach zainstalowanego oprogramowania. Narzędzia EDR nadal widzą nowy plik wykonywalny i połączenia sieciowe (SSH, testy portów) — to nie jest sposób na ich ominięcie.

### Aktualizacja

```bash
platform_state --update
```

Pobiera najnowsze wydanie dla swojego systemu, sprawdza SHA256 z `SHA256SUMS` i atomowo podmienia ten sam plik (jeśli program jest wywoływany przez symlink — plik, na który symlink wskazuje; sam link zostaje). Dla prywatnego repo token (fine-grained, tylko odczyt Contents) w `$PLATFORM_STATE_TOKEN` albo `~/.config/platform-state/token`. Uwzględnia `HTTPS_PROXY`.

## Konfiguracja

`~/.config/platform-state/config.yml` (albo `-c plik`, albo `$PLATFORM_STATE_CONFIG`).

```bash
platform_state --example > ~/.config/platform-state/config.yml      # opis wszystkich kluczy
platform_state --import-conf servers.conf > ~/.config/platform-state/config.yml   # ze starego skryptu
platform_state --check-config
```

Najkrótsza konfiguracja:

```yaml
hosts:
  - ssh: web1                 # alias z ~/.ssh/config
    services: [nginx]
    ports: [HTTP:80]
http:
  - url: https://www.example.com/
```

| Klucz hosta | Znaczenie |
|---|---|
| `ssh` | alias z `~/.ssh/config` albo `user@adres` |
| `label` | nazwa na ekranie |
| `services` | usługi systemd/OpenRC — muszą być `active` |
| `containers` | kontenery docker/podman — `running` (i `healthy`, jeśli mają healthcheck) |
| `db`, `db_cmd` | usługa bazy + `mysqladmin ping` (albo własne polecenie) |
| `fs` | próg zajętości dysku w % (domyślnie `thresholds.fs`) |
| `backup` | `borgmatic` albo `{kind: file, path: /ścieżka/znacznika, max_age: 2d}`; ostrzeżenie po `max_age` (domyślnie 26h), błąd po 2×`max_age` |
| `ports` | `Nazwa:port` albo `{name, port, address, from}` |

`from: <host>` — sprawdzenie (port albo strona) wykonuje wskazany host w ramach swojej sesji SSH (`nc`/`/dev/tcp`, `curl`/`wget`). Tak sprawdzisz usługę widoczną tylko z sieci wewnętrznej albo z reverse proxy. Bez `from` — sprawdza ten komputer.

Na hostach nic nie trzeba instalować: jedna sesja SSH (klucz, BatchMode) i krótki skrypt POSIX sh, tylko odczyt. Do `borgmatic list`, a czasem do `docker inspect` i `mysqladmin`, potrzebne jest `sudo -n` bez hasła dla tych poleceń — inaczej wiersz pokaże brak danych.

## Użycie

```bash
platform_state             # ekran na żywo, potem wynik zostaje w terminalu
platform_state --plain     # bez animacji
platform_state --json      # dla widgetu i skryptów
platform_state --no-nerd   # bez ikon Nerd Font
```

Kod wyjścia: `0` OK, `1` ostrzeżenia, `2` problemy, `3` błąd konfiguracji — nadaje się do crona i Rundecka.

## Widget KDE Plasma 6

```bash
platform_state widget install      # ~/.local/share/plasma/plasmoids/, bez roota
```

Potem prawy klik na panelu → *Dodaj widżety…* → **Platform State**. Na panelu ikona z kropką w kolorze stanu, po kliknięciu lista sekcji (opcjonalnie tylko ostrzeżenia i problemy). Widget uruchamia `platform_state --json` co N minut (domyślnie 5); w ustawieniach: ścieżka programu, plik konfiguracji, interwał. Przy błędach (FAIL) widget prosi o uwagę.

Widget jest wbudowany w binarkę: `--update` odświeża go automatycznie, a Plasma wczytuje nowe pliki po `systemctl --user restart plasma-plasmashell`. Usunięcie: `platform_state widget uninstall`.

SSH z widgetu działa bez terminala, więc klucz musi być bez hasła albo w agencie sesji (np. ksshaskpass + ssh-agent z autostartu).

## Licencja

GPL-3.0
