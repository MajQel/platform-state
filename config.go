package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Port struct {
	Name    string
	Port    int
	Address string // empty = the host's address (HostName from ~/.ssh/config)
	From    string // empty = from this computer; else the ssh alias of the host that checks it
}

type HTTPCheck struct {
	Name     string
	URL      string
	Expect   []int // accepted status codes; default 200
	From     string
	Insecure bool // skip TLS verification (self-signed)
}

type Backup struct {
	Kind   string // borgmatic | file
	Path   string // kind file: marker file whose mtime is the last backup
	MaxAge time.Duration
}

type Host struct {
	SSH        string // alias from ~/.ssh/config or user@address
	Label      string
	Services   []string
	Containers []string
	DB         string
	DBCmd      string // overrides "mysqladmin ping"
	FS         int    // fs warning threshold (%)
	Ports      []Port
	Backup     *Backup
	address    string // resolved
}

type Config struct {
	Title        string
	SSHTimeout   int
	TCPTimeout   int
	HTTPTimeout  int
	FSWarn       int
	MemWarn      int
	CertWarnDays int
	Hosts        []*Host
	HTTP         []HTTPCheck
	path         string
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9@._:-]+$`)

func defaultConfigPath() string {
	if p := os.Getenv("PLATFORM_STATE_CONFIG"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "platform-state", "config.yml")
}

func loadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v, err := yamlParse(string(b))
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	c, err := decodeConfig(v)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	c.path = path
	return c, nil
}

type cfgMap map[string]any

func (m cfgMap) keys() []string {
	if o, ok := m[orderKey].([]string); ok {
		return o
	}
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func asMap(v any, where string) (cfgMap, error) {
	if v == nil {
		return cfgMap{}, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected a map", where)
	}
	return cfgMap(m), nil
}

func asList(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	case string: // "a b c" or a single value
		var out []any
		for _, f := range strings.Fields(x) {
			out = append(out, f)
		}
		return out
	}
	return []any{v}
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func asInt(v any, def int, where string) (int, error) {
	if v == nil {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSuffix(asString(v), "%"))
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a number", where, asString(v))
	}
	return n, nil
}

func asBool(v any) bool {
	switch strings.ToLower(asString(v)) {
	case "true", "yes", "on", "1":
		return true
	}
	return false
}

func checkKeys(m cfgMap, where string, allowed ...string) error {
	ok := map[string]bool{orderKey: true}
	for _, a := range allowed {
		ok[a] = true
	}
	for k := range m {
		if !ok[k] {
			return fmt.Errorf("%s: unknown key %q (allowed: %s)", where, k, strings.Join(allowed, ", "))
		}
	}
	return nil
}

func decodeConfig(v any) (*Config, error) {
	root, err := asMap(v, "config")
	if err != nil {
		return nil, err
	}
	if err := checkKeys(root, "config", "title", "ssh_timeout", "tcp_timeout", "http_timeout",
		"thresholds", "hosts", "http"); err != nil {
		return nil, err
	}
	c := &Config{Title: asString(root["title"])}
	if c.Title == "" {
		c.Title = "INFRASTRUCTURE DASHBOARD"
	}
	if c.SSHTimeout, err = asInt(root["ssh_timeout"], 5, "ssh_timeout"); err != nil {
		return nil, err
	}
	if c.TCPTimeout, err = asInt(root["tcp_timeout"], 3, "tcp_timeout"); err != nil {
		return nil, err
	}
	if c.HTTPTimeout, err = asInt(root["http_timeout"], 8, "http_timeout"); err != nil {
		return nil, err
	}
	th, err := asMap(root["thresholds"], "thresholds")
	if err != nil {
		return nil, err
	}
	if err := checkKeys(th, "thresholds", "fs", "mem", "cert_days"); err != nil {
		return nil, err
	}
	if c.FSWarn, err = asInt(th["fs"], 90, "thresholds.fs"); err != nil {
		return nil, err
	}
	if c.MemWarn, err = asInt(th["mem"], 90, "thresholds.mem"); err != nil {
		return nil, err
	}
	if c.CertWarnDays, err = asInt(th["cert_days"], 14, "thresholds.cert_days"); err != nil {
		return nil, err
	}

	aliases := map[string]bool{}
	for i, hv := range asList(root["hosts"]) {
		where := fmt.Sprintf("hosts[%d]", i)
		hm, err := asMap(hv, where)
		if err != nil {
			return nil, err
		}
		h, err := decodeHost(hm, where, c.FSWarn)
		if err != nil {
			return nil, err
		}
		if aliases[h.SSH] {
			return nil, fmt.Errorf("%s: host %s listed twice", where, h.SSH)
		}
		aliases[h.SSH] = true
		c.Hosts = append(c.Hosts, h)
	}
	for i, hv := range asList(root["http"]) {
		where := fmt.Sprintf("http[%d]", i)
		hm, err := asMap(hv, where)
		if err != nil {
			return nil, err
		}
		if err := checkKeys(hm, where, "name", "url", "expect", "from", "insecure"); err != nil {
			return nil, err
		}
		hc := HTTPCheck{Name: asString(hm["name"]), URL: asString(hm["url"]), From: asString(hm["from"]), Insecure: asBool(hm["insecure"])}
		if !strings.HasPrefix(hc.URL, "http://") && !strings.HasPrefix(hc.URL, "https://") {
			return nil, fmt.Errorf("%s: url must start with http:// or https://", where)
		}
		if hc.Name == "" {
			hc.Name = strings.TrimPrefix(strings.TrimPrefix(hc.URL, "https://"), "http://")
		}
		for _, e := range asList(hm["expect"]) {
			n, err := asInt(e, 0, where+".expect")
			if err != nil || n < 100 || n > 599 {
				return nil, fmt.Errorf("%s.expect: %q is not an HTTP status", where, asString(e))
			}
			hc.Expect = append(hc.Expect, n)
		}
		if len(hc.Expect) == 0 {
			hc.Expect = []int{200}
		}
		c.HTTP = append(c.HTTP, hc)
	}
	// "from" must name a configured host (that is where the check runs, over its SSH session)
	for _, h := range c.Hosts {
		for _, p := range h.Ports {
			if p.From != "" && !aliases[p.From] {
				return nil, fmt.Errorf("host %s, port %s: from %q is not a configured host", h.SSH, p.Name, p.From)
			}
		}
	}
	for _, hc := range c.HTTP {
		if hc.From != "" && !aliases[hc.From] {
			return nil, fmt.Errorf("http %s: from %q is not a configured host", hc.Name, hc.From)
		}
	}
	if len(c.Hosts) == 0 && len(c.HTTP) == 0 {
		return nil, fmt.Errorf("nothing to check: add hosts or http")
	}
	return c, nil
}

func decodeHost(m cfgMap, where string, fsDef int) (*Host, error) {
	if err := checkKeys(m, where, "ssh", "label", "services", "containers", "db", "db_cmd", "fs", "ports", "backup"); err != nil {
		return nil, err
	}
	h := &Host{SSH: asString(m["ssh"]), Label: asString(m["label"]), DB: asString(m["db"]), DBCmd: asString(m["db_cmd"])}
	if h.SSH == "" || !nameRe.MatchString(h.SSH) {
		return nil, fmt.Errorf("%s: ssh must be an alias from ~/.ssh/config or user@address", where)
	}
	where = "host " + h.SSH
	if h.Label == "" {
		h.Label = h.SSH
	}
	for _, s := range asList(m["services"]) {
		if !nameRe.MatchString(asString(s)) {
			return nil, fmt.Errorf("%s: bad service name %q", where, asString(s))
		}
		h.Services = append(h.Services, asString(s))
	}
	for _, s := range asList(m["containers"]) {
		if !nameRe.MatchString(asString(s)) {
			return nil, fmt.Errorf("%s: bad container name %q", where, asString(s))
		}
		h.Containers = append(h.Containers, asString(s))
	}
	if h.DB != "" && !nameRe.MatchString(h.DB) {
		return nil, fmt.Errorf("%s: bad db service %q", where, h.DB)
	}
	var err error
	if h.FS, err = asInt(m["fs"], fsDef, where+".fs"); err != nil {
		return nil, err
	}
	for _, pv := range asList(m["ports"]) {
		p, err := decodePort(pv, where)
		if err != nil {
			return nil, err
		}
		h.Ports = append(h.Ports, p)
	}
	if bv, ok := m["backup"]; ok && bv != nil {
		b := &Backup{MaxAge: 26 * time.Hour}
		switch x := bv.(type) {
		case string:
			b.Kind = x
		case map[string]any:
			bm := cfgMap(x)
			if err := checkKeys(bm, where+".backup", "kind", "path", "max_age"); err != nil {
				return nil, err
			}
			b.Kind, b.Path = asString(bm["kind"]), asString(bm["path"])
			if s := asString(bm["max_age"]); s != "" {
				d, err := parseAge(s)
				if err != nil {
					return nil, fmt.Errorf("%s.backup.max_age: %v", where, err)
				}
				b.MaxAge = d
			}
		default:
			return nil, fmt.Errorf("%s.backup: expected borgmatic or {kind: ..., max_age: ...}", where)
		}
		switch {
		case b.Kind == "borgmatic":
		case b.Kind == "file" && strings.HasPrefix(b.Path, "/"):
		case b.Kind == "file":
			return nil, fmt.Errorf("%s.backup: kind file needs an absolute path", where)
		default:
			return nil, fmt.Errorf("%s.backup: kind must be borgmatic or file", where)
		}
		h.Backup = b
	}
	return h, nil
}

// parseAge: Go durations plus days, e.g. 26h, 90m, 2d.
func parseAge(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration (e.g. 26h, 2d)", s)
	}
	return d, nil
}

// decodePort: "Name:port", "port" or {name, port, address, from}.
func decodePort(v any, where string) (Port, error) {
	if s, ok := v.(string); ok {
		name, num := "TCP", s
		if i := strings.LastIndex(s, ":"); i >= 0 {
			name, num = s[:i], s[i+1:]
		}
		n, err := strconv.Atoi(num)
		if err != nil || n < 1 || n > 65535 || name == "" {
			return Port{}, fmt.Errorf("%s: bad port %q (expected Name:port)", where, s)
		}
		return Port{Name: name, Port: n}, nil
	}
	m, err := asMap(v, where+".ports")
	if err != nil {
		return Port{}, err
	}
	if err := checkKeys(m, where+".ports", "name", "port", "address", "from"); err != nil {
		return Port{}, err
	}
	n, err := asInt(m["port"], 0, where+".ports.port")
	if err != nil || n < 1 || n > 65535 {
		return Port{}, fmt.Errorf("%s: port must be 1-65535", where)
	}
	p := Port{Name: asString(m["name"]), Port: n, Address: asString(m["address"]), From: asString(m["from"])}
	if p.Name == "" {
		p.Name = "TCP"
	}
	return p, nil
}

// importServersConf converts the old INI servers.conf to the YAML config.
func importServersConf(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString("# platform_state — skonwertowane z " + filepath.Base(path) + "\n")
	out.WriteString("# opis kluczy: platform_state --example\n\nhosts:\n")
	secRe := regexp.MustCompile(`^\[([^]]+)\]$`)
	kvRe := regexp.MustCompile(`^([a-z]+)\s*=\s*(.*)$`)
	n := 0
	for i, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		if m := secRe.FindStringSubmatch(line); m != nil {
			if n > 0 {
				out.WriteString("\n")
			}
			fmt.Fprintf(&out, "  - ssh: %s\n", m[1])
			n++
			continue
		}
		m := kvRe.FindStringSubmatch(line)
		if m == nil || n == 0 {
			return "", fmt.Errorf("%s:%d: cannot read %q", path, i+1, line)
		}
		k, v := m[1], strings.TrimSpace(m[2])
		switch k {
		case "label":
			fmt.Fprintf(&out, "    label: %q\n", v)
		case "services":
			fmt.Fprintf(&out, "    services: [%s]\n", strings.Join(strings.Fields(v), ", "))
		case "db":
			fmt.Fprintf(&out, "    db: %s\n", v)
		case "fs":
			fmt.Fprintf(&out, "    fs: %s\n", v)
		case "ports":
			out.WriteString("    ports:\n")
			for _, p := range strings.Fields(v) {
				fmt.Fprintf(&out, "      - %s\n", p)
			}
		default:
			return "", fmt.Errorf("%s:%d: unknown key %q", path, i+1, k)
		}
	}
	if n == 0 {
		return "", fmt.Errorf("%s: no [host] sections", path)
	}
	return out.String(), nil
}
