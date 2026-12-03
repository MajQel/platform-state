package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

var version = "dev" // set by the release build: -ldflags "-X main.version=vX.Y.Z"

const usage = `platform_state %s — stan infrastruktury w jednym ekranie

Użycie:
  platform_state [opcje]
  platform_state widget install|uninstall    widget KDE Plasma 6 (czyta --json)

Opcje:
  -c PLIK              konfiguracja (domyślnie %s)
  --json               wynik jako JSON (dla widgetu / skryptów)
  --plain              bez animacji, tylko wynik końcowy
  --no-nerd            bez ikon Nerd Font (✔ ⚠ ✘)
  --no-color           bez kolorów (też: zmienna NO_COLOR)
  --check-config       sprawdź konfigurację i zakończ
  --example            wypisz przykładową konfigurację z opisem kluczy
  --import-conf PLIK   zamień stary servers.conf na YAML (na stdout)
  --update             pobierz najnowsze wydanie z GitHub i podmień ten plik
  --force              z --update: pobierz nawet tę samą wersję
  --demo               podgląd wyglądu na zmyślonych danych (bez sieci)
  --version            wersja

Kod wyjścia: 0 = OK, 1 = ostrzeżenia, 2 = problemy, 3 = błąd konfiguracji/użycia.
`

func main() {
	if len(os.Args) > 1 && os.Args[1] == "widget" {
		if err := widgetCmd(os.Args[2:]); err != nil {
			fail(err)
		}
		return
	}
	fs := flag.NewFlagSet("platform_state", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, usage, version, defaultConfigPath()) }
	cfgPath := fs.String("c", defaultConfigPath(), "")
	asJSON := fs.Bool("json", false, "")
	plain := fs.Bool("plain", false, "")
	noNerd := fs.Bool("no-nerd", false, "")
	noColor := fs.Bool("no-color", false, "")
	checkOnly := fs.Bool("check-config", false, "")
	example := fs.Bool("example", false, "")
	importConf := fs.String("import-conf", "", "")
	update := fs.Bool("update", false, "")
	force := fs.Bool("force", false, "")
	showVersion := fs.Bool("version", false, "")
	demo := fs.Bool("demo", false, "")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		os.Exit(3)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "nieznany argument: %s (zobacz --help)\n", fs.Arg(0))
		os.Exit(3)
	}

	switch {
	case *showVersion:
		fmt.Println(version)
		return
	case *example:
		fmt.Print(exampleConfig)
		return
	case *importConf != "":
		y, err := importServersConf(*importConf)
		if err != nil {
			fail(err)
		}
		fmt.Print(y)
		return
	case *update:
		if err := selfUpdate(*force); err != nil {
			fail(err)
		}
		return
	}

	if *demo {
		st := demoState()
		tty := isTTY(os.Stdout)
		r := &Renderer{nerd: !*noNerd, color: (tty || os.Getenv("FORCE_COLOR") != "") && !*noColor && os.Getenv("NO_COLOR") == ""}
		_, r.width = termSize()
		if *asJSON {
			os.Stdout.Write(jsonOutput(st))
		} else {
			fmt.Println(strings.Join(r.frame(st, 0), "\n"))
		}
		return
	}

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "brak konfiguracji %s\nutwórz ją: platform_state --example > %s\n", *cfgPath, *cfgPath)
			os.Exit(3)
		}
		fail(err)
	}
	if *checkOnly {
		fmt.Printf("%s: OK (%d hostów, %d stron)\n", cfg.path, len(cfg.Hosts), len(cfg.HTTP))
		return
	}

	resolveAddresses(cfg)
	st := newState(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { st.run(ctx); close(done) }()

	if *asJSON {
		<-done
		os.Stdout.Write(jsonOutput(st))
		os.Exit(exitCode(st))
	}

	tty := isTTY(os.Stdout)
	r := &Renderer{nerd: !*noNerd, color: tty && !*noColor && os.Getenv("NO_COLOR") == ""}
	_, r.width = termSize()
	if tty && !*plain {
		live(r, st, done)
	} else {
		<-done
	}
	_, r.width = termSize()
	fmt.Println(strings.Join(r.frame(st, 0), "\n"))
	os.Exit(exitCode(st))
}

// live redraws the dashboard on the alternate screen until all checks finish.
func live(r *Renderer, st *State, done <-chan struct{}) {
	restore := func() { os.Stdout.WriteString("\x1b[?25h\x1b[?1049l") }
	os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[2J")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGWINCH)
	defer signal.Stop(sig)
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	rows, _ := termSize()
	for f := 0; ; f++ {
		lines := r.frame(st, f)
		var b strings.Builder
		b.WriteString("\x1b[H")
		show := len(lines)
		if show > rows-1 {
			show = rows - 2
		}
		for _, l := range lines[:max(show, 0)] {
			b.WriteString(l + "\x1b[K\n")
		}
		if len(lines) > show {
			b.WriteString(r.fg(cGray, trunc(fmt.Sprintf("▼ jeszcze %d linii poza ekranem — powiększ okno", len(lines)-show), r.width-1)) + "\x1b[K\n")
		}
		b.WriteString("\x1b[J")
		os.Stdout.WriteString(b.String())
		select {
		case <-done:
			restore()
			return
		case s := <-sig:
			if s == syscall.SIGWINCH {
				rows, r.width = termSize()
				continue
			}
			restore()
			os.Exit(130)
		case <-tick.C:
		}
	}
}

func exitCode(st *State) int {
	_, n := st.snapshot()
	switch overall(n) {
	case Fail:
		return 2
	case Warn:
		return 1
	}
	return 0
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "platform_state:", err)
	os.Exit(3)
}
