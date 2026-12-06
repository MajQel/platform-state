package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testConfig(t *testing.T, src string) *Config {
	t.Helper()
	v, err := yamlParse(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := decodeConfig(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range c.Hosts {
		h.address = "192.0.2.1"
	}
	return c
}

const twoHosts = `
hosts:
  - ssh: proxy1
    services: [caddy]
  - ssh: app1
    services: [docker, cron]
    containers: [web, worker, gone]
    db: mariadb
    fs: 80
    backup: borgmatic
    ports:
      - name: Api
        port: 6701
        from: proxy1
http:
  - url: http://intranet.example.com/
    from: proxy1
`

func TestRemoteScriptSyntax(t *testing.T) {
	c := testConfig(t, twoHosts)
	st := newState(c)
	for i, h := range c.Hosts {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(st.remoteScript(i, h))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s\n%s", h.SSH, err, out, st.remoteScript(i, h))
		}
	}
	if s := st.remoteScript(0, c.Hosts[0]); !strings.Contains(s, "PORT p1_0") || !strings.Contains(s, "HTTP h0") {
		t.Fatalf("proxy script lacks proxied checks:\n%s", s)
	}
}

func TestApplyHost(t *testing.T) {
	c := testConfig(t, twoHosts)
	st := newState(c)
	st.applyHost(0, c.Hosts[0], "UP\nNOW 1000\nSVC caddy active\nMEM 100 1000\nFS 10 /\nPORT p1_0 ok\nHTTP h0 503\n")
	now := int64(200000)
	st.applyHost(1, c.Hosts[1], fmt.Sprintf("UP\nNOW %d\nSVC docker active\nSVC cron failed\nDB active fail\nMEM 950 1000\nFS 50 /\nFS 85 /var/lib\nCT web running healthy\nCT worker running starting\nCT gone missing -\nBK %d\n", now, now-30*3600))
	want := map[string]struct {
		st     Status
		detail string
	}{
		"srv_0": {OK, "Online"}, "svc_0_0": {OK, "active"}, "http_0": {Fail, "HTTP 503"},
		"port_1_0": {OK, "Reachable"}, "svc_1_1": {Fail, "failed"}, "db_1": {Warn, "ping"},
		"mem_1": {Warn, "95%"}, "fs_1": {Warn, "/var/lib"}, "ct_1_0": {OK, "healthy"},
		"ct_1_1": {Warn, "starting"}, "ct_1_2": {Fail, "brak kontenera"}, "bk_1": {Warn, "30 h"},
	}
	for k, w := range want {
		r := st.index[k]
		if r.Status != w.st || !strings.Contains(r.Detail, w.detail) {
			t.Errorf("%s: %v %q, want %v ~%q", k, r.Status, r.Detail, w.st, w.detail)
		}
	}
	if code := exitCode(st); code != 2 {
		t.Errorf("exit %d", code)
	}
}

func TestOfflineHostFailsProxied(t *testing.T) {
	c := testConfig(t, twoHosts)
	st := newState(c)
	st.applyHost(0, c.Hosts[0], "")
	if r := st.index["port_1_0"]; r.Status != Fail || !strings.Contains(r.Detail, "brak SSH") {
		t.Fatalf("%+v", r)
	}
}

func TestHTTPCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	}))
	defer srv.Close()
	c := testConfig(t, "http:\n  - url: "+srv.URL+"\n  - url: "+srv.URL+"/x\n    expect: [302]\n")
	st := newState(c)
	st.checkHTTP("http_0", c.HTTP[0])
	st.checkHTTP("http_1", c.HTTP[1])
	if st.index["http_0"].Status != Fail || st.index["http_1"].Status != OK {
		t.Fatalf("%+v %+v", st.index["http_0"], st.index["http_1"])
	}
}

func TestRenderNoPanic(t *testing.T) {
	c := testConfig(t, twoHosts)
	st := newState(c)
	for _, w := range []int{80, 140} {
		for _, nerd := range []bool{true, false} {
			r := &Renderer{nerd: nerd, color: true, width: w}
			for _, line := range r.frame(st, 3) {
				if vlen(line) > max(w, 40) {
					t.Errorf("width %d: line too long (%d): %q", w, vlen(line), line)
				}
			}
		}
	}
}

func TestSelfUpdate(t *testing.T) {
	bin := []byte("#!/bin/sh\necho new\n")
	sum := sha256.Sum256(bin)
	name := fmt.Sprintf("platform_state-%s-%s", runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.9.9","assets":[{"name":%q,"url":"%s/a/1"},{"name":"SHA256SUMS","url":"%s/a/2"}]}`, name, srv.URL, srv.URL)
		case "/a/1":
			w.Write(bin)
		case "/a/2":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		}
	}))
	defer srv.Close()
	updateAPI = srv.URL
	// update a copy of the test binary? os.Executable is the test binary itself — exercise releaseSum + download path only.
	got, err := releaseSum(srv.URL+"/a/2", name)
	if err != nil || got != hex.EncodeToString(sum[:]) {
		t.Fatalf("%v %s", err, got)
	}
	if _, err := releaseSum(srv.URL+"/a/2", "other"); err == nil {
		t.Fatal("missing name accepted")
	}
	_ = filepath.Join
	_ = os.Getpid
}

func TestServerRowNames(t *testing.T) {
	c := testConfig(t, "hosts:\n  - ssh: proxy1\n    label: VM1 - PROXY\n  - ssh: app1\n")
	st := newState(c)
	if a, b := st.index["srv_0"].Name, st.index["srv_1"].Name; a != "proxy1  VM1 - PROXY" || b != "app1" {
		t.Fatalf("before HOST: %q %q", a, b)
	}
	st.applyHost(1, c.Hosts[1], "UP\nHOST application-server.example.com\nMEM 1 2\nFS 1 /\n")
	if a, b := st.index["srv_0"].Name, st.index["srv_1"].Name; a != "proxy1              VM1 - PROXY" || b != "application-server  app1" {
		t.Fatalf("after HOST: %q %q", a, b)
	}
}

// Network mounts (NFS "server:/path", CIFS "//server/share") are not shown, also with a
// BusyBox-like df that rejects -l/-x.
func TestRemoteScriptSkipsNetworkFS(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	dir := t.TempDir()
	fake := `#!/bin/sh
for a; do case "$a" in -l|-x) echo "df: invalid option" >&2; exit 1;; esac; done
echo 'Filesystem 1024-blocks Used Available Capacity Mounted on'
echo '/dev/sda1 100 40 60 40% /'
echo 'nas1:/export/sw 100 85 15 85% /software'
echo '//nas1/share 100 90 10 90% /mnt/share'
echo 'tmpfs 100 1 99 1% /run'
`
	if err := os.WriteFile(filepath.Join(dir, "df"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	c := testConfig(t, "hosts:\n  - ssh: app1\n")
	st := newState(c)
	cmd := exec.Command("sh", "-s")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	cmd.Stdin = strings.NewReader(st.remoteScript(0, c.Hosts[0]))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var fs []string
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "FS ") {
			fs = append(fs, l)
		}
	}
	if strings.Join(fs, "|") != "FS 40 /" {
		t.Fatalf("FS lines: %q", fs)
	}
}
