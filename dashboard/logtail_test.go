package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	bootLines = "[20:00:00] [main/INFO]: Loading Minecraft 26.4.1 with Fabric Loader 0.19.5\n" +
		"[20:00:09] [Server thread/INFO]: Starting minecraft server version 26.4.1\n" +
		"[20:00:10] [Server thread/INFO]: Preparing level \"world\"\n" +
		"[20:00:20] [Server thread/INFO]: Done (9.1s)! For help, type \"help\"\n"
	joins = "[23:59:58] [Server thread/INFO]: Alex joined the game\n"
)

// console is an agent whose log a test writes. A new log takes the place of
// the old one, the way the game and run-server both do it.
func console(t *testing.T) (a *Agent, fresh, more func(string), dir string) {
	t.Helper()
	a, _ = folder(t, "world")
	dir = filepath.Join(a.cfg.ServerDir, "logs")
	os.MkdirAll(dir, 0o755)
	os.MkdirAll(filepath.Join(a.cfg.ServerDir, "mods"), 0o755)
	file := filepath.Join(dir, "latest.log")
	n := 0
	fresh = func(s string) {
		t.Helper()
		n++
		os.Rename(file, filepath.Join(dir, strings.Repeat("x", n)+".log"))
		if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		a.tail.poll()
	}
	more = func(s string) {
		t.Helper()
		f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(s)
		f.Close()
		a.tail.poll()
	}
	return a, fresh, more, dir
}

func TestLogStartsOverAtMidnight(t *testing.T) {
	a, fresh, more, dir := console(t)
	fresh(bootLines + joins)
	a.serverStarted()
	os.WriteFile(filepath.Join(a.cfg.ServerDir, "mods", "new.jar"), jarOf("new", "1", "*"), 0o644)
	if !a.state().ModsChanged {
		t.Fatal("a new mod doesn't ask for a restart")
	}
	// Someone leaves in the very last moment before the log starts over.
	f, _ := os.OpenFile(filepath.Join(dir, "latest.log"), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("[23:59:59] [Server thread/INFO]: Steve joined the game\n[23:59:59] [Server thread/INFO]: Alex left the game\n")
	f.Close()
	fresh("") // the file can be there before its first line
	more("[00:00:03] [Server thread/INFO]: <Steve> [main/INFO]: Loading Minecraft 1 with Fabric Loader 1\n")
	a.serverStarted()
	s := a.tail.summary()
	if !s.Ready || s.Minecraft != "26.4.1" || s.Loader != "0.19.5" || s.Level != "world" || len(s.Online) != 1 || s.Online["Steve"].IsZero() {
		t.Errorf("%+v", s)
	}
	if !a.state().ModsChanged {
		t.Error("the note that a restart is needed went away")
	}
	// The helper starts again after midnight, when the log says nothing of it.
	b := newAgent(a.cfg)
	b.tail.poll()
	b.serverStarted()
	if s := b.state(); !s.ModsChanged || s.Opened != "world" {
		t.Error("forgot the start", s.ModsChanged, s.Opened)
	}
	// Now the server really starts again.
	fresh("[00:10:00] [main/WARN]: something of a mod's\n")
	if s := a.tail.summary(); s.Ready || s.Minecraft != "" || s.Level != "" || len(s.Online) != 0 {
		t.Errorf("the old run is still there: %+v", s)
	}
	more(bootLines)
	a.serverStarted()
	if s := a.tail.summary(); !s.Ready || s.Minecraft != "26.4.1" {
		t.Errorf("%+v", s)
	}
	if a.state().ModsChanged {
		t.Error("asks for a restart that has just been")
	}
}

func TestStartIsSeenBehindAnotherLine(t *testing.T) {
	a, fresh, _, _ := console(t)
	fresh(bootLines + joins)
	fresh("an agent of Java's says hello\n[00:10:00] [main/INFO]: Loading Minecraft 27 with Fabric Loader 1\n")
	if s := a.tail.summary(); s.Ready || s.Minecraft != "27" || len(s.Online) != 0 {
		t.Errorf("%+v", s)
	}
}

func TestNewLogIsToldOnce(t *testing.T) {
	a, fresh, more, _ := console(t)
	told := make(chan bool, 9)
	a.tail.onNewLog = func() { told <- true }
	count := func(want int) {
		t.Helper()
		time.Sleep(50 * time.Millisecond)
		if len(told) != want {
			t.Fatalf("told %d times, not %d", len(told), want)
		}
	}
	fresh("")
	count(0) // there's nothing to know it by yet
	more(bootLines)
	count(1)
	more(joins)
	count(1)
	fresh("[00:00:03] [Server thread/INFO]: Saved the game\n")
	count(2)
}

func TestWhitelistSwitchWins(t *testing.T) {
	for _, line := range []string{"Whitelist is now turned on", "Whitelist is already turned on", "[Alex: Whitelist is now turned on]"} {
		a, fresh, more, _ := console(t)
		a.tail.onGuard = a.guarded
		fresh(bootLines)
		if err := a.changeProps(map[string]string{"white-list": "false", "motd": "later"}, true); err != nil {
			t.Fatal(err)
		}
		more("[21:00:00] [Server thread/INFO]: <Alex> Whitelist is now turned on\n[21:00:00] [Server thread/INFO]: [Alex] Whitelist is now turned on\n")
		time.Sleep(50 * time.Millisecond)
		if a.pending()["white-list"] != "false" {
			t.Fatal("chat switched it")
		}
		more("[21:00:00] [Server thread/INFO]: " + line + "\n")
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && len(a.pending()) != 1; time.Sleep(5 * time.Millisecond) {
		}
		if err := a.applyPending(); err != nil {
			t.Fatal(err)
		}
		if p := a.props(); p["white-list"] != "true" || p["motd"] != "later" {
			t.Errorf("%s: %v", line, p)
		}
	}
}
