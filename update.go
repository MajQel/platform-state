package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const repoSlug = "MajQel/platform-state"

// updateAPI can be overridden in tests.
var updateAPI = "https://api.github.com/repos/" + repoSlug

// token for a private repository: $PLATFORM_STATE_TOKEN or ~/.config/platform-state/token.
func updateToken() string {
	if t := os.Getenv("PLATFORM_STATE_TOKEN"); t != "" {
		return t
	}
	home, _ := os.UserHomeDir()
	b, _ := os.ReadFile(filepath.Join(home, ".config", "platform-state", "token"))
	return strings.TrimSpace(string(b))
}

func ghGet(url, accept string) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "platform_state/"+version)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if t := updateToken(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	cl := &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		if resp.StatusCode == 404 || resp.StatusCode == 401 {
			return nil, fmt.Errorf("%s: HTTP %d (prywatne repo? token w $PLATFORM_STATE_TOKEN albo ~/.config/platform-state/token)", url, resp.StatusCode)
		}
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return resp, nil
}

type ghRelease struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"assets"`
}

// selfUpdate replaces the running executable with the latest release asset.
// No package manager, no installer: one file in the user's directory is swapped atomically.
func selfUpdate(force bool) error {
	resp, err := ghGet(updateAPI+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return err
	}
	var rel ghRelease
	err = json.NewDecoder(resp.Body).Decode(&rel)
	resp.Body.Close()
	if err != nil {
		return fmt.Errorf("odpowiedź GitHub: %v", err)
	}
	if rel.Tag == version && !force {
		fmt.Printf("platform_state %s jest aktualny\n", version)
		return nil
	}
	want := fmt.Sprintf("platform_state-%s-%s", runtime.GOOS, runtime.GOARCH)
	var binURL, sumURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case want:
			binURL = a.URL
		case "SHA256SUMS":
			sumURL = a.URL
		}
	}
	if binURL == "" || sumURL == "" {
		return fmt.Errorf("wydanie %s nie ma pliku %s albo SHA256SUMS", rel.Tag, want)
	}
	expect, err := releaseSum(sumURL, want)
	if err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".platform_state-*")
	if err != nil {
		return fmt.Errorf("nie mogę pisać obok %s: %v", exe, err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	resp, err = ghGet(binURL, "application/octet-stream")
	if err != nil {
		tmp.Close()
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), resp.Body)
	resp.Body.Close()
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("pobieranie: %v", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != expect {
		return fmt.Errorf("suma SHA256 się nie zgadza (%s != %s) — plik odrzucony", got, expect)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), exe); err != nil {
		return err
	}
	fmt.Printf("platform_state: %s → %s (%s)\n", version, rel.Tag, exe)
	if _, err := os.Stat(plasmoidDir()); err == nil && runtime.GOOS == "linux" {
		// the widget ships inside the binary: refresh it with the new version's files
		cmd := exec.Command(os.Args[0], "widget", "install", "--force")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "aktualizacja widgetu nie powiodła się:", err)
		}
	}
	return nil
}

func releaseSum(url, name string) (string, error) {
	resp, err := ghGet(url, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS nie zawiera %s", name)
}
