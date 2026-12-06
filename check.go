package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Status int

const (
	Pending Status = iota
	OK
	Warn
	Fail
)

func (s Status) String() string {
	return [...]string{"pending", "ok", "warn", "fail"}[s]
}

type Row struct {
	Sec    string `json:"section"`
	Key    string `json:"-"`
	Name   string `json:"name"`
	Status Status `json:"-"`
	Detail string `json:"detail"`
	Pct    int    `json:"percent,omitempty"` // bar value (RAM, filesystem); 0 = no bar
}

type Section struct {
	ID, Title string
	Icon      string // Nerd Font glyph
	Color     int    // 256-color
}

var sections = []Section{
	{"srv", "SERWERY", "", 31},
	{"net", "USŁUGI (porty)", "", 37},
	{"http", "STRONY (HTTP)", "", 33},
	{"app", "APLIKACJE (usługi)", "", 99},
	{"ct", "KONTENERY", "", 67},
	{"db", "BAZY DANYCH", "", 166},
	{"mem", "PAMIĘĆ (RAM)", "", 132},
	{"fs", "FILESYSTEM", "", 36},
	{"bk", "BACKUPY", "", 140},
}

// State holds every row; checks update rows concurrently.
type State struct {
	mu    sync.Mutex
	rows  []*Row
	index map[string]*Row
	cfg   *Config
	start time.Time

	hostnames []string // per host: name reported by the host (HOST line); "" = not known yet
}

// renameServers names the SERWERY rows "<hostname>  <label>", hostnames padded to one width.
// Until a host answers, its SSH alias stands in for the hostname. Caller holds s.mu (or owns s).
func (s *State) renameServers() {
	names := make([]string, len(s.cfg.Hosts))
	wd := 0
	for i, h := range s.cfg.Hosts {
		names[i] = firstNonEmpty(s.hostnames[i], h.SSH)
		wd = max(wd, len([]rune(names[i])))
	}
	for i, h := range s.cfg.Hosts {
		n := names[i] + strings.Repeat(" ", wd-len([]rune(names[i])))
		if h.Label != "" && h.Label != names[i] {
			n += "  " + h.Label
		}
		s.index[fmt.Sprintf("srv_%d", i)].Name = strings.TrimRight(n, " ")
	}
}

func (s *State) setHostname(i int, name string) {
	name, _, _ = strings.Cut(name, ".") // short name, as hostname -s
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hostnames[i] = name
	s.renameServers()
}

func (s *State) add(sec, key, name string) {
	r := &Row{Sec: sec, Key: key, Name: name}
	s.rows = append(s.rows, r)
	s.index[key] = r
}

func (s *State) set(key string, st Status, detail string, pct int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.index[key]; r != nil && r.Status == Pending {
		r.Status, r.Detail, r.Pct = st, detail, pct
	}
}

// snapshot copies the rows and counts statuses.
func (s *State) snapshot() ([]Row, [4]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Row, len(s.rows))
	var n [4]int
	for i, r := range s.rows {
		out[i] = *r
		n[r.Status]++
	}
	return out, n
}

func newState(c *Config) *State {
	s := &State{index: map[string]*Row{}, cfg: c, start: time.Now()}
	for i, h := range c.Hosts {
		s.add("srv", fmt.Sprintf("srv_%d", i), "")
		for j, p := range h.Ports {
			where := h.Label
			if p.From != "" {
				where += " (z " + p.From + ")"
			}
			s.add("net", fmt.Sprintf("port_%d_%d", i, j), fmt.Sprintf("%s:%d @ %s", p.Name, p.Port, where))
		}
		for j, sv := range h.Services {
			s.add("app", fmt.Sprintf("svc_%d_%d", i, j), sv+" @ "+h.Label)
		}
		for j, ct := range h.Containers {
			s.add("ct", fmt.Sprintf("ct_%d_%d", i, j), ct+" @ "+h.Label)
		}
		if h.DB != "" {
			s.add("db", fmt.Sprintf("db_%d", i), fmt.Sprintf("%s (%s)", h.Label, h.DB))
		}
		s.add("mem", fmt.Sprintf("mem_%d", i), h.Label)
		s.add("fs", fmt.Sprintf("fs_%d", i), h.Label)
		if h.Backup != nil {
			s.add("bk", fmt.Sprintf("bk_%d", i), fmt.Sprintf("%s (%s)", h.Label, h.Backup.Kind))
		}
	}
	s.hostnames = make([]string, len(c.Hosts))
	s.renameServers()
	for i, hc := range c.HTTP {
		name := hc.Name
		if hc.From != "" {
			name += " (z " + hc.From + ")"
		}
		s.add("http", fmt.Sprintf("http_%d", i), name)
	}
	return s
}

func (c *Config) host(alias string) *Host {
	for _, h := range c.Hosts {
		if h.SSH == alias {
			return h
		}
	}
	return nil
}

// resolveAddresses: HostName from ~/.ssh/config (ssh -G does not connect).
func resolveAddresses(c *Config) {
	var wg sync.WaitGroup
	for _, h := range c.Hosts {
		wg.Add(1)
		go func(h *Host) {
			defer wg.Done()
			h.address = h.SSH[strings.LastIndex(h.SSH, "@")+1:]
			out, err := exec.Command("ssh", "-G", h.SSH).Output()
			if err != nil {
				return
			}
			for _, l := range strings.Split(string(out), "\n") {
				if f := strings.Fields(l); len(f) == 2 && f[0] == "hostname" {
					h.address = f[1]
					return
				}
			}
		}(h)
	}
	wg.Wait()
}

// run starts every check and returns when all are done.
func (s *State) run(ctx context.Context) {
	c := s.cfg
	var wg sync.WaitGroup
	for i, h := range c.Hosts {
		for j, p := range h.Ports {
			if p.From != "" {
				continue
			}
			wg.Add(1)
			go func(key, addr string) {
				defer wg.Done()
				s.checkTCP(key, addr)
			}(fmt.Sprintf("port_%d_%d", i, j), net.JoinHostPort(firstNonEmpty(p.Address, h.address), strconv.Itoa(p.Port)))
		}
		wg.Add(1)
		go func(i int, h *Host) {
			defer wg.Done()
			s.checkHost(ctx, i, h)
		}(i, h)
	}
	for i, hc := range c.HTTP {
		if hc.From != "" {
			continue
		}
		wg.Add(1)
		go func(i int, hc HTTPCheck) {
			defer wg.Done()
			s.checkHTTP(fmt.Sprintf("http_%d", i), hc)
		}(i, hc)
	}
	wg.Wait()
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

func (s *State) checkTCP(key, addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Duration(s.cfg.TCPTimeout)*time.Second)
	if err != nil {
		s.set(key, Fail, "Unreachable", 0)
		return
	}
	conn.Close()
	s.set(key, OK, "Reachable", 0)
}

func (s *State) checkHTTP(key string, hc HTTPCheck) {
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: hc.Insecure}, Proxy: nil}
	cl := &http.Client{
		Timeout:       time.Duration(s.cfg.HTTPTimeout) * time.Second,
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := cl.Get(hc.URL)
	if err != nil {
		msg := err.Error()
		if i := strings.LastIndex(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		s.set(key, Fail, msg, 0)
		return
	}
	resp.Body.Close()
	st, detail := Fail, fmt.Sprintf("HTTP %d", resp.StatusCode)
	for _, e := range hc.Expect {
		if e == resp.StatusCode {
			st = OK
		}
	}
	if st == Fail {
		detail += fmt.Sprintf(" (oczekiwane %s)", joinInts(hc.Expect))
	}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		days := int(time.Until(resp.TLS.PeerCertificates[0].NotAfter).Hours() / 24)
		detail += fmt.Sprintf(" · cert %d d", days)
		if days < s.cfg.CertWarnDays && st == OK {
			st = Warn
		}
	}
	s.set(key, st, detail, 0)
}

func joinInts(a []int) string {
	var s []string
	for _, n := range a {
		s = append(s, strconv.Itoa(n))
	}
	return strings.Join(s, "/")
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// remoteScript: one POSIX sh script per host (bash/dash/BusyBox ash, systemd or OpenRC).
// Output lines: UP | NOW <epoch> | HOST <hostname> | SVC <name> <state> | DB <state> <ping> | MEM <used> <total> |
// FS <pct> <mount> | CT <name> <status> <health> | BK <value> | PORT <id> ok|fail | HTTP <id> <code>
func (s *State) remoteScript(i int, h *Host) string {
	c := s.cfg
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	w("echo UP\necho \"NOW $(date +%%s)\"\necho \"HOST $(uname -n)\"\n")
	w(`svc_state() {
  if command -v systemctl >/dev/null 2>&1; then st=$(systemctl is-active "$1" 2>/dev/null); echo "${st:-unknown}"
  elif command -v rc-service >/dev/null 2>&1; then if rc-service "$1" status >/dev/null 2>&1; then echo active; else echo inactive; fi
  else echo unknown; fi
}
`)
	for _, sv := range h.Services {
		w("echo \"SVC %s $(svc_state %s)\"\n", sv, shq(sv))
	}
	if h.DB != "" {
		cmd := firstNonEmpty(h.DBCmd, "mysqladmin ping --silent")
		w("st=$(svc_state %s); ping=-\n", shq(h.DB))
		w("if [ \"$st\" = active ]; then if sh -c %s >/dev/null 2>&1 || sudo -n sh -c %s >/dev/null 2>&1; then ping=ok; else ping=fail; fi; fi\n", shq(cmd), shq(cmd))
		w("echo \"DB $st $ping\"\n")
	}
	w("free -m 2>/dev/null | awk '/^Mem:/ { print \"MEM\", $3, $2 }'\n")
	// local filesystems only: no NFS/CIFS/sshfs (GNU df -l; the awk also drops "server:/x" and "//server/x"
	// devices for BusyBox, whose df has neither -l nor -x)
	w(`{ df -P -l -x tmpfs -x devtmpfs -x squashfs -x overlay -x nfs -x nfs4 -x cifs -x smb3 -x fuse.sshfs 2>/dev/null \
  || df -P 2>/dev/null | awk '$1 !~ /^(tmpfs|devtmpfs|dev|udev|shm|run|none|overlay)$/ && $1 !~ /^\/dev\/loop/'; } \
  | awk 'NR > 1 && $1 !~ /^[^\/]*:/ && $1 !~ /^\/\// { sub(/%%/, "", $5); print "FS", $5, $6 }'
`)
	if len(h.Containers) > 0 {
		w(`ct_state() {
  f='{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}'
  for rt in docker podman; do
    command -v $rt >/dev/null 2>&1 || continue
    o=$($rt inspect -f "$f" "$1" 2>/dev/null) || o=$(sudo -n $rt inspect -f "$f" "$1" 2>/dev/null) || o=""
    [ -n "$o" ] && { echo "$o"; return; }
  done
  echo "missing -"
}
`)
		for _, ct := range h.Containers {
			w("echo \"CT %s $(ct_state %s)\"\n", ct, shq(ct))
		}
	}
	if bk := h.Backup; bk != nil {
		switch bk.Kind {
		case "borgmatic":
			w(`t=$( { timeout 90 sudo -n borgmatic list --last 1 --json 2>/dev/null || timeout 90 borgmatic list --last 1 --json 2>/dev/null; } | grep -o '"time": *"[^"]*"' | tail -1 | sed 's/.*"\([^"]*\)"$/\1/')
[ -n "$t" ] && t=$(date -d "$t" +%%s 2>/dev/null || echo "-")
echo "BK ${t:--}"
`)
		case "file":
			w("echo \"BK $(stat -c %%Y %s 2>/dev/null || date -r %s +%%s 2>/dev/null || echo -)\"\n", shq(bk.Path), shq(bk.Path))
		}
	}
	// checks other hosts' ports / pages from this host
	tcp := c.TCPTimeout
	for hi, oh := range c.Hosts {
		for j, p := range oh.Ports {
			if p.From != h.SSH {
				continue
			}
			addr := firstNonEmpty(p.Address, oh.address)
			w("if command -v nc >/dev/null 2>&1; then nc -z -w %d %s %d >/dev/null 2>&1; else timeout %d bash -c 'exec 3<>/dev/tcp/%s/%d' >/dev/null 2>&1; fi && echo \"PORT p%d_%d ok\" || echo \"PORT p%d_%d fail\"\n",
				tcp, shq(addr), p.Port, tcp, addr, p.Port, hi, j, hi, j)
		}
	}
	for k, hc := range c.HTTP {
		if hc.From != h.SSH {
			continue
		}
		k1, k2 := "", ""
		if hc.Insecure {
			k1, k2 = " -k", " --no-check-certificate"
		}
		w("if command -v curl >/dev/null 2>&1; then c=$(curl -s%s -o /dev/null -m %d -w '%%{http_code}' %s 2>/dev/null); else c=$(wget -q -S -O /dev/null -T %d%s %s 2>&1 | awk '/HTTP\\//{c=$2} END{print c}'); fi\necho \"HTTP h%d ${c:-000}\"\n",
			k1, c.HTTPTimeout, shq(hc.URL), c.HTTPTimeout, k2, shq(hc.URL), k)
	}
	return b.String()
}

func (s *State) checkHost(ctx context.Context, i int, h *Host) {
	c := s.cfg
	limit := time.Duration(c.SSHTimeout+20) * time.Second
	if h.Backup != nil && h.Backup.Kind == "borgmatic" {
		limit += 90 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(cctx, "ssh", "-o", "BatchMode=yes", "-o", fmt.Sprintf("ConnectTimeout=%d", c.SSHTimeout),
		"-o", "StrictHostKeyChecking=accept-new", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=2",
		"-o", "LogLevel=ERROR", h.SSH, "sh", "-s")
	cmd.Stdin = strings.NewReader(s.remoteScript(i, h))
	out, _ := cmd.Output()
	s.applyHost(i, h, string(out))
}

func (s *State) applyHost(i int, h *Host, out string) {
	c := s.cfg
	up := false
	var now int64
	svc := map[string]string{}
	ct := map[string][2]string{}
	dbSt, dbPing, bk := "", "", ""
	used, total, fsPct, fsMnt := -1, -1, -1, "-"
	ports := map[string]bool{}
	codes := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 {
			continue
		}
		arg := func(n int) string {
			if n < len(f) {
				return f[n]
			}
			return ""
		}
		switch f[0] {
		case "UP":
			up = true
		case "HOST":
			s.setHostname(i, arg(1))
		case "NOW":
			now, _ = strconv.ParseInt(arg(1), 10, 64)
		case "SVC":
			svc[arg(1)] = arg(2)
		case "DB":
			dbSt, dbPing = arg(1), arg(2)
		case "MEM":
			used, _ = strconv.Atoi(arg(1))
			total, _ = strconv.Atoi(arg(2))
		case "FS":
			if p, err := strconv.Atoi(arg(1)); err == nil && p > fsPct {
				fsPct, fsMnt = p, strings.Join(f[2:], " ")
			}
		case "CT":
			ct[arg(1)] = [2]string{arg(2), arg(3)}
		case "BK":
			bk = arg(1)
		case "PORT":
			ports[arg(1)] = arg(2) == "ok"
		case "HTTP":
			codes[arg(1)], _ = strconv.Atoi(arg(2))
		}
	}
	key := func(p string) string { return fmt.Sprintf("%s_%d", p, i) }
	if !up {
		s.set(key("srv"), Fail, "Offline / brak SSH", 0)
		for j := range h.Services {
			s.set(fmt.Sprintf("svc_%d_%d", i, j), Fail, "brak połączenia SSH", 0)
		}
		for j := range h.Containers {
			s.set(fmt.Sprintf("ct_%d_%d", i, j), Fail, "brak połączenia SSH", 0)
		}
		for _, k := range []string{"db", "mem", "fs", "bk"} {
			s.set(key(k), Fail, "brak połączenia SSH", 0)
		}
		s.failProxied(h, "brak SSH do "+h.Label)
		return
	}
	s.set(key("srv"), OK, "Online", 0)
	for j, name := range h.Services {
		if st := svc[name]; st == "active" {
			s.set(fmt.Sprintf("svc_%d_%d", i, j), OK, "active", 0)
		} else {
			s.set(fmt.Sprintf("svc_%d_%d", i, j), Fail, firstNonEmpty(st, "brak danych"), 0)
		}
	}
	for j, name := range h.Containers {
		st, health := ct[name][0], ct[name][1]
		k := fmt.Sprintf("ct_%d_%d", i, j)
		switch {
		case st == "running" && (health == "healthy" || health == "none"):
			s.set(k, OK, strings.TrimSuffix("running ("+health+")", " (none)"), 0)
		case st == "running" && health == "starting":
			s.set(k, Warn, "running (starting)", 0)
		case st == "missing" || st == "":
			s.set(k, Fail, "brak kontenera (albo brak dostępu do docker/podman)", 0)
		default:
			s.set(k, Fail, strings.TrimSpace(st+" "+strings.ReplaceAll(health, "none", "")), 0)
		}
	}
	if h.DB != "" {
		switch {
		case dbSt == "active" && dbPing == "ok":
			s.set(key("db"), OK, "active, ping OK", 0)
		case dbSt == "active":
			s.set(key("db"), Warn, "active, ping nieudany / brak dostępu", 0)
		default:
			s.set(key("db"), Fail, firstNonEmpty(dbSt, "brak danych"), 0)
		}
	}
	if total > 0 && used >= 0 {
		pct := used * 100 / total
		st := OK
		if pct >= c.MemWarn {
			st = Warn
		}
		s.set(key("mem"), st, fmt.Sprintf("%3d%%  %d/%d MB", pct, used, total), max(pct, 1))
	} else {
		s.set(key("mem"), Fail, "nie udało się odczytać RAM", 0)
	}
	switch {
	case fsPct < 0:
		s.set(key("fs"), Fail, "nie udało się odczytać df", 0)
	case fsPct >= 98:
		s.set(key("fs"), Fail, fmt.Sprintf("%3d%%  %s (prawie pełny)", fsPct, fsMnt), max(fsPct, 1))
	case fsPct >= h.FS:
		s.set(key("fs"), Warn, fmt.Sprintf("%3d%%  %s (próg %d%%)", fsPct, fsMnt, h.FS), max(fsPct, 1))
	default:
		s.set(key("fs"), OK, fmt.Sprintf("%3d%%  %s", fsPct, fsMnt), max(fsPct, 1))
	}
	if b := h.Backup; b != nil {
		t, err := strconv.ParseInt(bk, 10, 64)
		if err != nil || now == 0 {
			s.set(key("bk"), Fail, "brak danych (uprawnienia? sudo -n borgmatic)", 0)
		} else {
			age := time.Duration(now-t) * time.Second
			st := OK
			switch {
			case age > 2*b.MaxAge:
				st = Fail
			case age > b.MaxAge:
				st = Warn
			}
			s.set(key("bk"), st, "ostatni "+humanAge(age)+" temu", 0)
		}
	}
	// results this host collected for other hosts
	for hi, oh := range c.Hosts {
		for j, p := range oh.Ports {
			if p.From != h.SSH {
				continue
			}
			k := fmt.Sprintf("port_%d_%d", hi, j)
			if okp, seen := ports[fmt.Sprintf("p%d_%d", hi, j)]; seen && okp {
				s.set(k, OK, "Reachable", 0)
			} else {
				s.set(k, Fail, "Unreachable", 0)
			}
		}
	}
	for k, hc := range c.HTTP {
		if hc.From != h.SSH {
			continue
		}
		code := codes[fmt.Sprintf("h%d", k)]
		st := Fail
		for _, e := range hc.Expect {
			if e == code {
				st = OK
			}
		}
		detail := fmt.Sprintf("HTTP %d", code)
		if code == 0 {
			detail = "brak odpowiedzi"
		} else if st == Fail {
			detail += fmt.Sprintf(" (oczekiwane %s)", joinInts(hc.Expect))
		}
		s.set(fmt.Sprintf("http_%d", k), st, detail, 0)
	}
}

// failProxied marks checks that should have run from host h.
func (s *State) failProxied(h *Host, why string) {
	for hi, oh := range s.cfg.Hosts {
		for j, p := range oh.Ports {
			if p.From == h.SSH {
				s.set(fmt.Sprintf("port_%d_%d", hi, j), Fail, why, 0)
			}
		}
	}
	for k, hc := range s.cfg.HTTP {
		if hc.From == h.SSH {
			s.set(fmt.Sprintf("http_%d", k), Fail, why, 0)
		}
	}
}

func humanAge(d time.Duration) string {
	switch {
	case d < 0:
		return "0 min"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d d", int(d.Hours()/24))
}
