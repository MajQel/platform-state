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
	oneCol      bool // piped output: one column, nothing cut short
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

func (r *Renderer) header(color int, icon, title string) string {
	text := title
	if r.nerd {
		text = icon + "  " + title
	}
	if r.nerd && r.color {
		return fmt.Sprintf("\x1b[38;5;%dm\x1b[48;5;%dm\x1b[38;5;234m\x1b[1m %s \x1b[0m\x1b[38;5;%dm\x1b[0m", color, color, text, color)
	}
	return r.bold(r.fg(color, "▌ "+text))
}

func (r *Renderer) bar(pct int) string {
	filled := (pct*barW + 50) / 100
	filled = min(max(filled, 1), barW)
	var b strings.Builder
	for i := 0; i < barW; i++ {
		if i < filled {
			b.WriteString(r.fg(grad[i], "█"))
		} else {
			b.WriteString(r.fg(cEmpty, "░"))
		}
	}
	return b.String()
}

func (r *Renderer) row(rw Row, nameW, colW, frame int) string {
	line := "  " + r.icon(rw.Status, frame) + " " + pad(trunc(rw.Name, nameW), nameW) + "  "
	rest := colW - vlen(line)
	if rw.Status == Pending {
		return line + r.fg(cGray, trunc("sprawdzanie...", rest))
	}
	if rw.Pct > 0 && rest >= barW+8 {
		line += r.bar(rw.Pct) + " "
		rest -= barW + 1
	}
	c := cGray
	if rw.Status != OK {
		c = statusColor(rw.Status)
	}
	return line + r.fg(c, trunc(rw.Detail, rest))
}

// frame renders the whole screen.
func (r *Renderer) frame(st *State, frame int) string {
	rows, n := st.snapshot()
	w := max(r.width, 40)
	twoCol := !r.oneCol && w >= minColW*2+3
	colW := w
	if twoCol {
		colW = (w - 3) / 2
	}
	nameW := 0
	for _, rw := range rows {
		nameW = max(nameW, utf8.RuneCountInString(rw.Name))
	}
	nameW = min(nameW, colW*45/100)

	var blocks [][]string
	for _, sec := range sections {
		var lines []string
		for _, rw := range rows {
			if rw.Sec == sec.ID {
				lines = append(lines, r.row(rw, nameW, colW, frame))
			}
		}
		if len(lines) > 0 {
			blocks = append(blocks, append(append([]string{r.header(sec.Color, sec.Icon, sec.Title)}, lines...), ""))
		}
	}

	var out []string
	out = append(out, "",
		"  "+r.bold(r.fg(37, strings.TrimSpace(r.glyph("", "")+"  "+st.cfg.Title))),
		"  "+r.fg(cGray, fmt.Sprintf("%s  ·  %d hostów  ·  %d sprawdzeń", st.start.Format("2006-01-02 15:04:05"), len(st.cfg.Hosts), len(rows))),
		"")
	if twoCol {
		var left, right []string
		for _, b := range blocks {
			if len(left) <= len(right) {
				left = append(left, b...)
			} else {
				right = append(right, b...)
			}
		}
		for i := 0; i < max(len(left), len(right)); i++ {
			l, rr := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				rr = right[i]
			}
			out = append(out, strings.TrimRight(pad(l, colW)+"   "+rr, " "))
		}
	} else {
		for _, b := range blocks {
			out = append(out, b...)
		}
	}

	out = append(out, r.header(71, "", "PODSUMOWANIE"))
	verdict, c := "WSZYSTKO OK", cGreen
	switch {
	case n[Pending] > 0:
		verdict, c = "SPRAWDZANIE...", cGray
	case n[Fail] > 0:
		verdict, c = "SĄ PROBLEMY", cRed
	case n[Warn] > 0:
		verdict, c = "OSTRZEŻENIA", cYellow
	}
	out = append(out, fmt.Sprintf("  %s — %s %d  %s %d  %s %d  %s", r.bold(r.fg(c, verdict)),
		r.fg(cGreen, "OK:"), n[OK], r.fg(cYellow, "WARN:"), n[Warn], r.fg(cRed, "FAIL:"), n[Fail],
		r.fg(cGray, fmt.Sprintf("(%ds)", int(time.Since(st.start).Seconds())))), "")
	return strings.Join(out, "\n")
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

func termWidth() int {
	cmd := exec.Command("stty", "size")
	if tty, err := os.Open("/dev/tty"); err == nil {
		defer tty.Close()
		cmd.Stdin = tty
	}
	if out, err := cmd.Output(); err == nil {
		if f := strings.Fields(string(out)); len(f) == 2 {
			if c, err := strconv.Atoi(f[1]); err == nil && c > 0 {
				return c
			}
		}
	}
	if c, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && c > 0 {
		return c
	}
	return 80
}
