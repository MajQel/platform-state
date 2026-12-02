package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritePlasmoid(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "pl")
	if err := writePlasmoid(dest, "/home/u/.local/bin/platform_state"); err != nil {
		t.Fatal(err)
	}
	if err := writePlasmoid(dest, "/opt/a&b/platform_state"); err != nil { // upgrade in place
		t.Fatal(err)
	}
	var meta struct {
		KPlugin struct{ Id, Version string }
	}
	b, _ := os.ReadFile(filepath.Join(dest, "metadata.json"))
	if err := json.Unmarshal(b, &meta); err != nil || meta.KPlugin.Id != plasmoidID || meta.KPlugin.Version != "dev" {
		t.Fatalf("%v %+v", err, meta)
	}
	x, _ := os.ReadFile(filepath.Join(dest, "contents", "config", "main.xml"))
	if !strings.Contains(string(x), "/opt/a&amp;b/platform_state") {
		t.Fatalf("command not filled:\n%s", x)
	}
	for _, f := range []string{"contents/ui/main.qml", "contents/ui/configGeneral.qml", "contents/config/config.qml"} {
		if _, err := os.Stat(filepath.Join(dest, f)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(dest + ".new"); err == nil {
		t.Error("temp dir left behind")
	}
}
