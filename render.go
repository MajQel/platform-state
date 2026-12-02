package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	cGreen  = 78
	cYellow = 221
	cRed    = 203
	cGray   = 244
	cEmpty  = 238
	barW    = 10
	minColW = 44
)

var (
	grad    = []int{41, 77, 113, 149, 185, 221, 214, 208, 202, 196}
	spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	ansiRe  = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")
)

type Renderer struct {
	nerd, color bool
	width       int
}

func (r *Renderer) fg(c int, s string) string {
	if !r.color || s == "" {
		return s
	}
	return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[0m", c, s)
}

func (r *Renderer) bold(s string) string {
	if !r.color {
		return s
	}
	return "\x1b[1m" + s + "\x1b[0m"
}

func (r *Renderer) glyph(nerd, plain string) string {
	if r.nerd {
		return nerd
	}
	return plain
}

func vlen(s string) int { return utf8.RuneCountInString(ansiRe.ReplaceAllString(s, "")) }

func trunc(s string, n int) string {
	rs := []rune(s)
	switch {
	case n <= 0:
		return ""
	case len(rs) <= n:
		return s
	case n == 1:
		return "…"
	}
	return string(rs[:n-1]) + "…"
}

func pad(s string, n int) string {
	if d := n - vlen(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func statusColor(st Status) int {
	switch st {
	case OK:
		return cGreen
	case Warn:
		return cYellow
	case Fail:
		return cRed
	}
	return cGray
}

func (r *Renderer) icon(st Status, frame int) string {
	switch st {
	case OK:
		return r.fg(cGreen, r.glyph("", "✔"))
	case Warn:
		return r.fg(cYellow, r.glyph("", "⚠"))
	case Fail:
		return r.fg(cRed, r.glyph("", "✘"))
	}
	return r.fg(cGray, spinner[frame%len(spinner)])
}

// header: powerline pill + gray rule up to width (make_header in the old script).
func (r *Renderer) header(color int, icon, title string, width int) string {
	text := title
	if r.nerd {
		text = icon + "  " + title
	}
	capL, capR := "", ""
	if r.nerd {
		capL, capR = "\ue0b6", "\ue0b4"
	}
	inner := " " + text + " "
	pl := utf8.RuneCountInString(capL + capR)
	inner = trunc(inner, max(width-pl-1, 3))
	fill := max(width-pl-utf8.RuneCountInString(inner)-1, 0)
	rule := strings.Repeat("─", fill)
	if !r.color {
		return capL + inner + capR + " " + rule
	}
	return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[48;5;%d;38;5;16m\x1b[1m%s\x1b[0m\x1b[38;5;%dm%s\x1b[38;5;%dm %s\x1b[0m",
		color, capL, color, inner, color, capR, cGray, rule)
}

func (r *Renderer) barVis() int {
	if r.nerd {
		return barW + 2
	}
	return barW
}

// bar: background-colored cells with rounded caps (make_bar in the old script).
func (r *Renderer) bar(pct int) string {
	pct = min(pct, 100)
	f := (pct*barW + 50) / 100
	if pct > 0 && f == 0 {
		f = 1
	}
	var b strings.Builder
	if !r.color {
		for i := 0; i < barW; i++ {
			if i < f {
				b.WriteString("█")
			} else {
				b.WriteString("░")
			}
		}
		if r.nerd {
			return "[" + b.String() + "]"
		}
		return b.String()
	}
	for i := 0; i < barW; i++ {
		c := cEmpty
		if i < f {
			c = grad[i*len(grad)/barW]
		}
		fmt.Fprintf(&b, "\x1b[48;5;%dm ", c)
	}
	if !r.nerd {
		return b.String() + "\x1b[0m"
	}
	lc, rc := cEmpty, cEmpty
	if f > 0 {
		lc = grad[0]
	}
	if f >= barW {
		rc = grad[len(grad)-1]
	}
	return fmt.Sprintf("\x1b[38;5;%dm\ue0b6%s\x1b[0m\x1b[38;5;%dm\ue0b4\x1b[0m", lc, b.String(), rc)
}

// fit: cut with "…" and pad to n.
func fit(s string, n int) string {
	if n < 1 {
		return ""
	}
	return pad(trunc(s, n), n)
}

func (r *Renderer) row(rw Row, width, nameW, frame int) string {
	ic := r.icon(rw.Status, frame)
	tc := func(s string) string { return s }
	detail := rw.Detail
	switch rw.Status {
	case Pending:
		tc = func(s string) string { return r.fg(cGray, s) }
		detail = "sprawdzanie..."
	case Warn:
		tc = func(s string) string { return r.fg(cYellow, s) }
	case Fail:
		tc = func(s string) string { return r.fg(cRed, s) }
	}
	name := fit(rw.Name, nameW)
	mx := width - 3
	if rw.Status != Pending && rw.Pct > 0 && mx >= nameW+2+r.barVis()+6 {
		return " " + ic + " " + tc(name+"  ") + r.bar(rw.Pct) + tc(fit(" "+detail, mx-nameW-2-r.barVis()))
	}
	return " " + ic + " " + tc(fit(name+"  "+detail, mx))
}

func (r *Renderer) block(sec Section, rows []Row, width, frame int) []string {
	out := []string{r.header(sec.Color, sec.Icon, sec.Title, width)}
	maxLen := 0
	for _, rw := range rows {
		maxLen = max(maxLen, utf8.RuneCountInString(rw.Name))
	}
	nameW := max(min(maxLen, width*55/100), 6)
	for _, rw := range rows {
		out = append(out, r.row(rw, width, nameW, frame))
	}
	return out
}

// frame renders the whole screen (build_frame in the old script).
func (r *Renderer) frame(st *State, frame int) []string {
	rows, n := st.snapshot()
	usable := max(r.width-1, 10)
	colW := usable
	twoCol := usable >= minColW*2+3
	if twoCol {
		colW = (usable - 3) / 2
	}
	blank := strings.Repeat(" ", colW)

	out := []string{
		r.header(37, "\uf0e4", st.cfg.Title, usable),
		r.fg(cGray, fit(fmt.Sprintf("  %s  ·  %d hostów  ·  %d sprawdzeń", st.start.Format("2006-01-02 15:04:05"), len(st.cfg.Hosts), len(rows)), usable)),
		"",
	}
	var col0, col1 []string
	for _, sec := range sections {
		var sr []Row
		for _, rw := range rows {
			if rw.Sec == sec.ID {
				sr = append(sr, rw)
			}
		}
		if len(sr) == 0 {
			continue
		}
		b := r.block(sec, sr, colW, frame)
		if twoCol && len(col1) < len(col0) {
			if len(col1) > 0 {
				col1 = append(col1, blank)
			}
			col1 = append(col1, b...)
		} else {
			if len(col0) > 0 {
				col0 = append(col0, blank)
			}
			col0 = append(col0, b...)
		}
	}
	if twoCol {
		sep := " " + r.fg(cGray, "│") + " "
		for i := 0; i < max(len(col0), len(col1)); i++ {
			l, rr := blank, blank
			if i < len(col0) {
				l = pad(col0[i], colW)
			}
			if i < len(col1) {
				rr = col1[i]
			}
			out = append(out, l+sep+rr)
		}
	} else {
		out = append(out, col0...)
	}

	out = append(out, "", r.header(71, "\uf080", "PODSUMOWANIE", usable))
	counts := fmt.Sprintf("OK: %d  WARN: %d  FAIL: %d  (%ds)", n[OK], n[Warn], n[Fail], int(time.Since(st.start).Seconds()))
	var c int
	var txt string
	switch {
	case n[Pending] > 0:
		c, txt = cGray, fmt.Sprintf("%s Zbieranie danych... %d/%d  —  %s", spinner[frame%len(spinner)], len(rows)-n[Pending], len(rows), counts)
	case n[Fail] > 0:
		c, txt = cRed, r.glyph("\uf00d", "✘")+" SĄ PROBLEMY  —  "+counts
	case n[Warn] > 0:
		c, txt = cYellow, r.glyph("\uf071", "⚠")+" OSTRZEŻENIA  —  "+counts
	default:
		c, txt = cGreen, r.glyph("\uf00c", "✔")+" WSZYSTKO OK  —  "+counts
	}
	out = append(out, r.bold(r.fg(c, strings.TrimRight(fit(" "+txt, usable), " "))))
	return out
}

type jsonReport struct {
	Version   string     `json:"version"`
	Title     string     `json:"title"`
	Generated string     `json:"generated"`
	Elapsed   float64    `json:"elapsed_s"`
	Status    string     `json:"status"`
	Counts    jsonCounts `json:"counts"`
	Sections  []jsonSec  `json:"sections"`
}

type jsonCounts struct {
	OK   int `json:"ok"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

type jsonSec struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Rows  []jsonRow `json:"rows"`
}

type jsonRow struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Detail  string `json:"detail"`
	Percent int    `json:"percent,omitempty"`
}

func jsonOutput(st *State) []byte {
	rows, n := st.snapshot()
	rep := jsonReport{Version: version, Title: st.cfg.Title, Generated: st.start.Format(time.RFC3339),
		Elapsed: time.Since(st.start).Round(time.Millisecond).Seconds(), Status: overall(n).String(),
		Counts: jsonCounts{n[OK], n[Warn], n[Fail]}}
	for _, sec := range sections {
		js := jsonSec{ID: sec.ID, Title: sec.Title}
		for _, rw := range rows {
			if rw.Sec == sec.ID {
				js.Rows = append(js.Rows, jsonRow{rw.Name, rw.Status.String(), rw.Detail, rw.Pct})
			}
		}
		if len(js.Rows) > 0 {
			rep.Sections = append(rep.Sections, js)
		}
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	return append(b, '\n')
}

func overall(n [4]int) Status {
	switch {
	case n[Fail] > 0:
		return Fail
	case n[Warn] > 0:
		return Warn
	}
	return OK
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func termSize() (rows, cols int) {
	cmd := exec.Command("stty", "size")
	if tty, err := os.Open("/dev/tty"); err == nil {
		defer tty.Close()
		cmd.Stdin = tty
	}
	if out, err := cmd.Output(); err == nil {
		if f := strings.Fields(string(out)); len(f) == 2 {
			r, err1 := strconv.Atoi(f[0])
			c, err2 := strconv.Atoi(f[1])
			if err1 == nil && err2 == nil && c > 0 {
				return r, c
			}
		}
	}
	rows, cols = 24, 120
	if c, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && c > 0 {
		cols = c
	}
	if l, err := strconv.Atoi(os.Getenv("LINES")); err == nil && l > 0 {
		rows = l
	}
	return rows, cols
}
