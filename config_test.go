package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExampleConfigLoads(t *testing.T) {
	v, err := yamlParse(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	c, err := decodeConfig(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Hosts) < 2 || len(c.HTTP) < 1 {
		t.Fatalf("example: %+v", c)
	}
	h := c.Hosts[1]
	if h.Backup == nil || h.Backup.Kind != "borgmatic" || h.Backup.MaxAge != 26*time.Hour {
		t.Fatalf("backup: %+v", h.Backup)
	}
	var proxied bool
	for _, p := range h.Ports {
		if p.From != "" {
			proxied = true
		}
	}
	if !proxied {
		t.Error("example should show a port checked from a proxy")
	}
}

func TestConfigErrors(t *testing.T) {
	cases := map[string]string{
		"hosts:\n  - ssh: a\n    colour: red\n":                         "unknown key",
		"hosts:\n  - ssh: a\n    ports: [Web:99999]\n":                  "bad port",
		"hosts:\n  - ssh: a\n    ports:\n      - {port: 80, from: b}\n": "not a configured host",
		"http:\n  - url: ftp://x\n":                                     "http://",
		"hosts:\n  - ssh: a\n    backup: {kind: file}\n":                "absolute path",
		"title: x\n": "nothing to check",
	}
	for src, want := range cases {
		v, err := yamlParse(src)
		if err == nil {
			_, err = decodeConfig(v)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", src, err, want)
		}
	}
}

func TestImportServersConf(t *testing.T) {
	f := filepath.Join(t.TempDir(), "servers.conf")
	os.WriteFile(f, []byte("# c\n[web1]\nlabel = VM1 - WEB\nservices = nginx php-fpm\nports = HTTP:80 App:8080\ndb = mariadb\nfs = 85\n\n[root@192.0.2.10]\nservices = smbd\n"), 0o644)
	y, err := importServersConf(f)
	if err != nil {
		t.Fatal(err)
	}
	v, err := yamlParse(y)
	if err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	c, err := decodeConfig(v)
	if err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	h := c.Hosts[0]
	if h.Label != "VM1 - WEB" || len(h.Ports) != 2 || h.Ports[1].Port != 8080 || h.FS != 85 || h.DB != "mariadb" {
		t.Fatalf("%+v", h)
	}
	if c.Hosts[1].SSH != "root@192.0.2.10" {
		t.Fatalf("%+v", c.Hosts[1])
	}
}
