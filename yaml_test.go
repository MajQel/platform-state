package main

import (
	"reflect"
	"testing"
)

func TestYAMLSubset(t *testing.T) {
	src := `
# komentarz
title: "Dom # nie komentarz"
ssh_timeout: 5
hosts:
  - ssh: web1          # alias
    label: VM1 - WEB
    services: [nginx, "php-fpm"]
    ports:
      - HTTP:80
      - name: App
        port: 8080
        from: proxy1
    backup: {kind: borgmatic, max_age: 26h}
  - ssh: db1
    services:
      - mariadb
empty:
`
	v, err := yamlParse(src)
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	if m["title"] != "Dom # nie komentarz" || m["ssh_timeout"] != "5" {
		t.Fatalf("scalars: %#v", m)
	}
	hosts := m["hosts"].([]any)
	if len(hosts) != 2 {
		t.Fatalf("hosts: %#v", hosts)
	}
	h0 := hosts[0].(map[string]any)
	if h0["label"] != "VM1 - WEB" || !reflect.DeepEqual(h0["services"], []any{"nginx", "php-fpm"}) {
		t.Fatalf("h0: %#v", h0)
	}
	ports := h0["ports"].([]any)
	if ports[0] != "HTTP:80" || ports[1].(map[string]any)["from"] != "proxy1" {
		t.Fatalf("ports: %#v", ports)
	}
	if h0["backup"].(map[string]any)["max_age"] != "26h" {
		t.Fatalf("flow map: %#v", h0["backup"])
	}
	if !reflect.DeepEqual(hosts[1].(map[string]any)["services"], []any{"mariadb"}) {
		t.Fatalf("block list: %#v", hosts[1])
	}
	if v, ok := m["empty"]; !ok || v != nil {
		t.Fatalf("empty: %#v", v)
	}
	if got := m[orderKey].([]string); !reflect.DeepEqual(got, []string{"title", "ssh_timeout", "hosts", "empty"}) {
		t.Fatalf("order: %v", got)
	}
}

func TestYAMLErrors(t *testing.T) {
	for _, bad := range []string{
		"a: 1\n  b: 2\n",  // unexpected indentation
		"a: 1\na: 2\n",    // duplicate
		"list: [a, b\n",   // unterminated
		"hosts:\n\t- a\n", // tab
		"just text\n",     // no key
	} {
		if _, err := yamlParse(bad); err == nil {
			t.Errorf("accepted: %q", bad)
		}
	}
}
