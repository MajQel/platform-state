package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed plasmoid
var plasmoidFS embed.FS

const plasmoidID = "com.github.majqel.platformstate"

const widgetUsage = `Użycie: platform_state widget install|uninstall [--force]

  install     instaluje widget KDE Plasma 6 dla bieżącego użytkownika
              (~/.local/share/plasma/plasmoids/%s);
              potem: prawy klik na panelu → Dodaj widżety → „Platform State”
  uninstall   usuwa widget
  --force     instaluj, nawet jeśli nie wykryto sesji KDE Plasma
`

func plasmoidDir() string {
	home, _ := os.UserHomeDir()
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "plasma", "plasmoids", plasmoidID)
}

// plasmaAvailable: Linux, a KDE session or plasmashell on PATH.
func plasmaAvailable() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if strings.Contains(strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP")), "KDE") {
		return true
	}
	_, err := exec.LookPath("plasmashell")
	return err == nil
}

func widgetCmd(args []string) error {
	force := false
	var action string
	for _, a := range args {
		switch a {
		case "--force", "-force":
			force = true
		case "install", "uninstall":
			action = a
		default:
			fmt.Fprintf(os.Stderr, widgetUsage, plasmoidID)
			return fmt.Errorf("nieznany argument %q", a)
		}
	}
	dest := plasmoidDir()
	switch action {
	case "install":
		if !plasmaAvailable() && !force {
			return fmt.Errorf("nie wykryto KDE Plasma (widget działa tylko w Plasma 6 na Linuksie; --force wymusza)")
		}
		exe, err := invokedPath()
		if err != nil {
			return err
		}
		upgrade := false
		if _, err := os.Stat(dest); err == nil {
			upgrade = true
		}
		if err := writePlasmoid(dest, exe); err != nil {
			return err
		}
		fmt.Printf("widget zainstalowany: %s\n", dest)
		if upgrade {
			fmt.Println("to aktualizacja — Plasma wczyta nową wersję po: systemctl --user restart plasma-plasmashell")
		} else {
			fmt.Println("dodaj go: prawy klik na panelu/pulpicie → Dodaj widżety… → „Platform State”")
		}
		fmt.Printf("program: %s (zmienisz w ustawieniach widgetu)\n", exe)
		return nil
	case "uninstall":
		if _, err := os.Stat(dest); err != nil {
			return fmt.Errorf("widget nie jest zainstalowany (%s)", dest)
		}
		if err := os.RemoveAll(dest); err != nil {
			return err
		}
		fmt.Printf("usunięto %s\n", dest)
		return nil
	}
	fmt.Fprintf(os.Stderr, widgetUsage, plasmoidID)
	return fmt.Errorf("podaj install albo uninstall")
}

// writePlasmoid writes the embedded package to dest (replacing it), filling in the
// program path and version.
func writePlasmoid(dest, exe string) error {
	tmp := dest + ".new"
	os.RemoveAll(tmp)
	err := fs.WalkDir(plasmoidFS, "plasmoid", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("plasmoid", p)
		target := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := plasmoidFS.ReadFile(p)
		if err != nil {
			return err
		}
		s := strings.ReplaceAll(string(b), "@VERSION@", strings.TrimPrefix(version, "v"))
		s = strings.ReplaceAll(s, "@COMMAND@", xmlEscape(exe))
		return os.WriteFile(target, []byte(s), 0o644)
	})
	if err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// invokedPath: the path the program was started by, symlinks kept (e.g. ~/.bin/platform_state),
// so re-pointing the link switches the version the widget runs too.
func invokedPath() (string, error) {
	if p, err := exec.LookPath(os.Args[0]); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs, nil
		}
	}
	return os.Executable()
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
