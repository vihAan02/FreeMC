package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type answers func(*http.Request) (*http.Response, error)

func (f answers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPackServer(t *testing.T) {
	a := &Agent{cfg: Config{PackDir: filepath.Join(t.TempDir(), "pack")}}
	if id, _, s := a.packSettings(); id != "my-server" || s.Address != "" {
		t.Fatal(id, s)
	}
	if err := a.setPackServer(packServer{" My server ", " 203.0.113.5:25570 "}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(a.settingsPath(), []byte(`{"id":"other","memoryMB":4096,"home":"https://example.com","server":{"name":"a","address":"b"}}`), 0o644)
	if err := a.setPackServer(packServer{"My server", "play.example.com"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(a.settingsPath())
	var got map[string]any
	if json.Unmarshal(b, &got) != nil || got["home"] != "https://example.com" || got["memoryMB"] != 4096.0 {
		t.Fatalf("the rest of the file changed: %s", b)
	}
	if id, _, s := a.packSettings(); id != "other" || s != (packServer{"My server", "play.example.com"}) {
		t.Fatal(id, s)
	}
	for _, bad := range []packServer{{"x", ""}, {"x", "a b"}, {"x", "a:0"}, {"x", "a:70000"}, {"x", "a:99999"}, {"x", "https://a"}, {"x", "a:1:2"}, {"", "a"}, {"a\nb", "a"}, {"\U0001F384", "a"}, {strings.Repeat("x", 61), "a"}, {strings.Repeat("\u4e16", 40), "a"}, {"a\u00a0b", "a"}, {"a\u200bb", "a"}} {
		if a.setPackServer(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	os.WriteFile(a.settingsPath(), []byte(`{`), 0o644)
	if a.setPackServer(packServer{"x", "a"}) == nil {
		t.Error("wrote over a damaged file")
	}
}

func TestNoPageYet(t *testing.T) {
	a := &Agent{cfg: Config{PackDir: t.TempDir()}}
	was := releaseHTTP
	defer func() { releaseHTTP = was }()
	releaseHTTP = &http.Client{Transport: answers(func(r *http.Request) (*http.Response, error) {
		t.Errorf("asked %s", r.URL)
		return nil, errors.New("no")
	})}
	if page, latest := a.packPage(); page != "" || latest != "" {
		t.Error(page, latest)
	}
	if v, changed := a.newest(context.Background(), 0); v != "" || changed {
		t.Error(v, changed)
	}
}

func TestNewest(t *testing.T) {
	a := &Agent{cfg: Config{PackDir: t.TempDir(), PackRepo: "o/r"}}
	was := releaseHTTP
	defer func() { releaseHTTP = was }()
	body, status, asked := `{"version":"3"}`, 200, 0
	var fail error
	releaseHTTP = &http.Client{Transport: answers(func(r *http.Request) (*http.Response, error) {
		asked++
		if r.URL.String() != "https://github.com/o/r/releases/latest/download/latest.json" {
			t.Errorf("asked %s", r.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, fail
	})}
	check := func(within time.Duration, version string, changed bool, times int) {
		t.Helper()
		if v, c := a.newest(context.Background(), within); v != version || c != changed || asked != times {
			t.Fatalf("got %q %v after %d requests", v, c, asked)
		}
	}
	status = 404 // nothing published yet
	check(0, "", false, 1)
	status = 200
	check(time.Hour, "", false, 1)
	check(0, "3", false, 2) // the first answer isn't news
	body = `{"version":"4"}`
	check(0, "4", true, 3)
	check(0, "4", false, 4)
	for _, bad := range []string{`{"version":"5\" } evil"}`, `{}`, `<html>`} {
		body = bad
		a.release.asked = time.Time{}
		if v, c := a.newest(context.Background(), 0); v != "4" || c {
			t.Fatal(v, c)
		}
	}
	fail = errors.New("offline")
	if v, c := a.newest(context.Background(), 0); v != "4" || c {
		t.Fatal(v, c)
	}
}

func TestReminderLine(t *testing.T) {
	line := reminder("my-server", "My Server", "12", "https://github.com/o/r/releases/latest", "Alex")
	text, ok := strings.CutPrefix(line, "tellraw Alex ")
	var c map[string]any
	if !ok || json.Unmarshal([]byte(text), &c) != nil || c["translate"] != "modpack.my-server.12" || !strings.Contains(c["fallback"].(string), "press Update") {
		t.Fatal(line)
	}
	long := reminder(strings.Repeat("x", 40), strings.Repeat("<", 60), strings.Repeat("9", 41), "https://github.com/"+strings.Repeat("o", 139)+"/releases/latest", strings.Repeat("N", 16))
	for _, l := range []string{line, long} {
		if _, err := checkCommand(l); err != nil {
			t.Errorf("%d characters: %v", len(l), err)
		}
	}
}

// Whoever joins right after a release is the one who finds out about it here,
// so everyone who's already on has to hear of it too.
func TestReleaseFoundByAJoinReachesEveryone(t *testing.T) {
	a := &Agent{cfg: Config{PackDir: t.TempDir(), PackRepo: "o/r"}}
	was := releaseHTTP
	defer func() { releaseHTTP = was }()
	body := `{"version":"3"}`
	releaseHTTP = &http.Client{Transport: answers(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	for _, c := range []struct{ body, version, to string }{{body, "3", "Alex"}, {`{"version":"4"}`, "4", "@a"}, {`{"version":"4"}`, "4", "Alex"}} {
		body, a.release.asked = c.body, time.Time{}
		if v, to := a.whomToRemind(context.Background(), "Alex"); v != c.version || to != c.to {
			t.Errorf("got %q for %s, want %q for %s", v, to, c.version, c.to)
		}
	}
}
