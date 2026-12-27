package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// folder is an agent for a server folder that has one world, called name.
func folder(t *testing.T, name string) (*Agent, func(p string) string) {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{ServerDir: filepath.Join(dir, "server"), WorkDir: filepath.Join(dir, "work"), BackupDir: filepath.Join(dir, "backups")}
	for _, d := range []string{filepath.Join(cfg.ServerDir, name), cfg.WorkDir, cfg.BackupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(cfg.ServerDir, name, "level.dat"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(cfg.ServerDir, "server.properties"), []byte("# mine\nlevel-name="+escape(name)+"\nlevel-seed=1\nmotd=hi\n"), 0o644)
	return newAgent(cfg), func(p string) string {
		b, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			return ""
		}
		return string(b)
	}
}

var day = time.Date(2026, 3, 9, 23, 59, 0, 0, time.UTC)

func TestAsideName(t *testing.T) {
	long := strings.Repeat("a", maxWorld)
	for _, c := range []struct {
		name, want string
		taken      []string
	}{
		{"world", "world before 2026-03-09", nil},
		{"world", "world before 2026-03-09 2", []string{"World Before 2026-03-09"}},
		{"world", "world before 2026-03-09 3", []string{"world before 2026-03-09", "world before 2026-03-09 2"}},
		{long, long[:43] + " before 2026-03-09", nil},
		{long, long[:41] + " before 2026-03-09 2", []string{long[:43] + " before 2026-03-09"}},
		{strings.Repeat("b", 40) + "   " + long[:18], strings.Repeat("b", 40) + " before 2026-03-09", nil},
		{"W\u00f6rld", "W_rld before 2026-03-09", nil},
		{"\u4e16\u754c", "world before 2026-03-09", nil},
		{"mods", "mods before 2026-03-09", nil},
		{".hidden", "hidden before 2026-03-09", nil},
	} {
		taken := map[string]bool{}
		for _, x := range c.taken {
			taken[strings.ToLower(x)] = true
		}
		got := asideName(c.name, day, taken)
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.name, got, c.want)
		}
		if err := checkWorld(got); err != nil {
			t.Errorf("%q can't be used later: %v", got, err)
		}
	}
	all := map[string]bool{}
	for range 120 {
		n := asideName(long, day, all)
		if all[n] || checkWorld(n) != nil {
			t.Fatalf("%q", n)
		}
		all[n] = true
	}
}

func TestRenew(t *testing.T) {
	a, read := folder(t, "world")
	a.savePending(map[string]string{"level-seed": "older", "level-name": "elsewhere", "motd": "later"})
	for i, to := range []string{"world before 2026-03-09", "world before 2026-03-09 2"} {
		x, err := a.renewal(day)
		if err != nil || x != (renewal{"world", to}) {
			t.Fatal(x, err)
		}
		if err := a.renew(x, "s = 2"); err != nil {
			t.Fatal(err)
		}
		if a.noWorld("world") != true || a.noWorld(to) {
			t.Fatal("the folder wasn't renamed")
		}
		if got := read("server/server.properties"); !strings.HasPrefix(got, "# mine\nlevel-name=world\nlevel-seed=s \\= 2\n") {
			t.Fatalf("%q", got)
		}
		if _, err := a.renewal(day); err == nil || !strings.Contains(err.Error(), "no world") {
			t.Fatal("made a world again that isn't there", err)
		}
		if err := a.renew(renewal{"world", "x"}, ""); err == nil {
			t.Fatal("a second press did something")
		}
		os.MkdirAll(filepath.Join(a.cfg.ServerDir, "world"), 0o755)
		os.WriteFile(filepath.Join(a.cfg.ServerDir, "world", "level.dat"), []byte{byte('0' + i)}, 0o644)
	}
	if read("server/world before 2026-03-09/level.dat") != "old" || read("server/world before 2026-03-09 2/level.dat") != "0" {
		t.Error("the old worlds got mixed up")
	}
	// What waited for a restart doesn't win over the new world, and the rest
	// still arrives.
	if err := a.applyPending(); err != nil {
		t.Fatal(err)
	}
	if p := a.props(); p["level-seed"] != "s = 2" || p["level-name"] != "world" || p["motd"] != "later" {
		t.Error(p)
	}
	list, err := a.worlds()
	if err != nil || len(list) != 3 || !list[0].Active || list[0].Name != "world" {
		t.Error(list, err)
	}
}

func TestRenewChangesNothingWhenItCant(t *testing.T) {
	a, read := folder(t, "world")
	was := read("server/server.properties")
	same := func(why string, err error) {
		t.Helper()
		if err == nil || read("server/world/level.dat") != "old" || read("server/server.properties") != was {
			t.Errorf("%s: %v", why, err)
		}
	}
	os.Mkdir(filepath.Join(a.cfg.ServerDir, "taken"), 0o755)
	same("a name that's taken", a.renew(renewal{"world", "taken"}, ""))
	same("a name with a way out", a.renew(renewal{"world", "../out"}, ""))
	same("another world is in use now", a.renew(renewal{"other", "x"}, ""))
	a.rest.save(Restore{Scope: "world", Name: "b", World: "world"})
	same("a seed the file can't hold", a.renew(renewal{"world", "x"}, "a\x00b"))
	if a.rest.last().World != "world" || !a.noWorld("x") {
		t.Error("the restore or the folder didn't go back", a.rest.last())
	}

	// A link, and a folder that isn't a world.
	dir := a.cfg.ServerDir
	os.Rename(filepath.Join(dir, "world"), filepath.Join(dir, "real"))
	os.Symlink("real", filepath.Join(dir, "world"))
	if _, err := a.renewal(day); err == nil || !strings.Contains(err.Error(), "link") {
		t.Error("a link:", err)
	}
	same("a link", a.renew(renewal{"world", "x"}, ""))
	if a.noWorld("world") {
		t.Error("the world behind a link wasn't seen")
	}
	os.Remove(filepath.Join(dir, "world"))
	os.Symlink("/nowhere/world", filepath.Join(dir, "world"))
	if a.noWorld("world") {
		t.Error("a link that can't be followed isn't proof that there's no world")
	}
	os.Remove(filepath.Join(dir, "world"))
	if _, err := a.renewal(day); err == nil || !a.noWorld("world") {
		t.Error("no folder:", err)
	}
	os.Mkdir(filepath.Join(dir, "world"), 0o755)
	if _, err := a.renewal(day); err == nil || !a.noWorld("world") {
		t.Error("an empty folder:", err)
	}
}

func TestNoWorldIsAlwaysSaid(t *testing.T) {
	a, _ := folder(t, "world")
	for _, want := range []bool{false, true} {
		b, _ := json.Marshal(a.state())
		var got map[string]any
		json.Unmarshal(b, &got)
		if v, ok := got["noWorld"].(bool); !ok || v != want {
			t.Errorf("%s", b)
		}
		os.RemoveAll(filepath.Join(a.cfg.ServerDir, "world"))
	}
}

func TestWaitingSettingsGiveWay(t *testing.T) {
	a, _ := folder(t, "world")
	step := func(running bool, changes map[string]string) {
		t.Helper()
		if err := a.changeProps(changes, running); err != nil {
			t.Fatal(err)
		}
	}
	step(true, map[string]string{"level-seed": "older", "max-players": "6"})
	step(false, map[string]string{"level-seed": "newer"})
	if m := a.pending(); len(m) != 1 || m["max-players"] != "6" {
		t.Fatal(m)
	}
	if err := a.applyPending(); err != nil {
		t.Fatal(err)
	}
	if p := a.props(); p["level-seed"] != "newer" || p["max-players"] != "6" {
		t.Error(p)
	}
	step(true, map[string]string{"motd": "a"})
	step(false, map[string]string{"motd": "b"})
	if _, err := os.Stat(a.pendingFile()); err == nil {
		t.Error("an empty note was left")
	}
}

// Undoing a restore has to reach the world that was restored, wherever that
// is by now.
func TestUndoAfterRenew(t *testing.T) {
	a, read := folder(t, "world")
	put := func(p, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(a.cfg.WorkDir, "..", p)), 0o755)
		if err := os.WriteFile(filepath.Join(a.cfg.WorkDir, "..", p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	restore := func(text string) {
		t.Helper()
		put("work/staging/new/level.dat", text)
		if err := a.rest.commit("b.tar.gz", "world", "world"); err != nil {
			t.Fatal(err)
		}
	}
	restore("restored")
	if err := a.renew(renewal{"world", "aside"}, ""); err != nil {
		t.Fatal(err)
	}
	put("server/world/level.dat", "new")
	if r := a.rest.last(); r.World != "aside" || r.Undone {
		t.Fatal(r)
	}
	if err := a.rest.undo(a.level()); err != nil {
		t.Fatal(err)
	}
	if read("server/world/level.dat") != "new" || read("server/aside/level.dat") != "old" || !a.rest.last().Undone {
		t.Error("undo went to the wrong world", read("server/world/level.dat"), read("server/aside/level.dat"))
	}

	// With the world set aside and no new one yet, a restore puts one there.
	if err := a.renew(renewal{"world", "aside2"}, ""); err != nil {
		t.Fatal(err)
	}
	restore("again")
	if read("server/world/level.dat") != "again" || !a.rest.last().Undone {
		t.Error("restore with nothing to replace", a.rest.last())
	}
	if err := a.rest.undo("world"); err == nil {
		t.Error("there was nothing to go back to")
	}

	// A restored world that was deleted since comes back by an undo.
	restore("third")
	os.RemoveAll(filepath.Join(a.cfg.ServerDir, "world"))
	if err := a.rest.undo("elsewhere"); err != nil || read("server/world/level.dat") != "again" {
		t.Error("undo after a delete", err)
	}

	// Cut off before anything was moved, with nothing in the way.
	os.RemoveAll(filepath.Join(a.cfg.ServerDir, "world"))
	a.rest.save(Restore{Scope: "world:world", Name: "in progress"})
	if err := a.rest.recover(); err != nil || a.rest.last() != nil {
		t.Error("recover", err)
	}
}

// ---- the questions and the jobs ----

// machine is the whole helper over a folder. A script plays systemctl: the
// file "on" is there while the server runs, and "calls" has what was asked.
func machine(t *testing.T) (*Web, *Agent, func(p string) string) {
	t.Helper()
	a, read := folder(t, "world")
	dir := filepath.Dir(a.cfg.ServerDir)
	os.WriteFile(filepath.Join(a.cfg.ServerDir, "eula.txt"), []byte("eula=not-minecraft\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "systemctl"), []byte(`#!/bin/sh
cd "$(dirname "$0")"
if [ "$1" = show ]; then
	while [ "$1" != -- ]; do shift; done
	shift
	for u; do
		s=inactive; [ "$u" != minecraft.service ] || [ ! -e on ] || s=active
		printf 'Id=%s\nLoadState=loaded\nActiveState=%s\nSubState=x\nNRestarts=0\n\n' "$u" $s
	done
	exit
fi
echo "$2" >> calls
case $2 in
start) touch on ;;
stop) [ -e stubborn ] || rm -f on ;;
esac
`), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	sock, err := os.MkdirTemp("", "mcd")
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.AgentSock = filepath.Join(sock, "a")
	l, err := net.Listen("unix", a.cfg.AgentSock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: a.routes()}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close(); os.RemoveAll(sock) })
	cfg := a.cfg
	cfg.StateDir, cfg.Service, cfg.BackupUnit, cfg.NightUnit, cfg.BuildUnit = filepath.Join(dir, "state"), "minecraft.service", "b.service", "n.service", "i.service"
	os.Mkdir(cfg.StateDir, 0o700)
	return newWeb(cfg), a, read
}

func ask(t *testing.T, f http.HandlerFunc, body string) (int, string, Ask) {
	t.Helper()
	rec := httptest.NewRecorder()
	f(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)))
	var out struct {
		Error string
		Ask   Ask
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Error, out.Ask
}

func (w *Web) settle(t *testing.T) Op {
	t.Helper()
	for range 200 {
		w.mu.Lock()
		op := w.op
		w.mu.Unlock()
		if op.Done {
			return op
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the job never ended")
	return Op{}
}

func chunkyJar(t *testing.T, a *Agent, name string) {
	t.Helper()
	os.MkdirAll(filepath.Join(a.cfg.ServerDir, "mods"), 0o755)
	if err := os.WriteFile(filepath.Join(a.cfg.ServerDir, "mods", name), jarOf("chunky", "1", "server"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestQuestionHoldsWhatWasFilledIn(t *testing.T) {
	w, a, _ := machine(t)
	to := "world before " + time.Now().Format("2006-01-02")
	chunkyJar(t, a, "map.jar")
	tokens := map[string]string{}
	for _, f := range []string{`"seed":""`, `"seed":"random"`, `"seed":"5"`, `"seed":"5","ahead":500`, `"seed":"5","ahead":10000`, `"ahead":1000`} {
		for name, h := range map[string]http.HandlerFunc{"renew": w.renewWorld, "use": w.useWorld} {
			code, e, q := ask(t, h, `{"name":"b","new":true,`+f+`}`)
			if code != http.StatusConflict {
				t.Fatal(name, f, code, e)
			}
			if tokens[q.Token] != "" {
				t.Errorf("%s with %s has the same question as %s", name, f, tokens[q.Token])
			}
			tokens[q.Token] = name + " " + f
			if name == "renew" && (q.Title != "Regenerate world?" || q.Action != "Regenerate" || !q.Danger || !strings.Contains(q.Body, to) || !strings.Contains(q.Body, "empty inventory")) {
				t.Errorf("%+v", q)
			}
		}
	}
	_, _, q := ask(t, w.renewWorld, `{"seed":" 5 ","ahead":3000}`)
	if !strings.Contains(q.Body, "The seed is \u201c5\u201d.") || !strings.Contains(q.Body, "3,000 blocks each way") {
		t.Error(q.Body)
	}
	if code, _, again := ask(t, w.renewWorld, `{"seed":"6","ahead":3000,"confirm":"`+q.Token+`"}`); code != http.StatusConflict || again.Token == q.Token {
		t.Error("a yes for one seed counted for another")
	}
	for _, bad := range []string{`"seed":"a\nb"`, `"seed":"a\u0000"`, `"seed":"a\u2028b"`, `"seed":"` + strings.Repeat("\u00e9", 101) + `"`, `"ahead":499`, `"ahead":10001`, `"ahead":-1`} {
		for _, h := range []http.HandlerFunc{w.renewWorld, w.useWorld} {
			if code, e, _ := ask(t, h, `{"name":"b","new":true,`+bad+`}`); code != http.StatusUnprocessableEntity || e == "" {
				t.Error(bad, code, e)
			}
		}
	}
	if code, e, _ := ask(t, w.renewWorld, `{"seed":"`+strings.Repeat("\u00e9", 100)+`"}`); code != http.StatusConflict {
		t.Error("100 letters", code, e)
	}
	// Switching to a world that's there makes nothing, so these don't count.
	os.MkdirAll(filepath.Join(a.cfg.ServerDir, "b"), 0o755)
	os.WriteFile(filepath.Join(a.cfg.ServerDir, "b", "level.dat"), nil, 0o644)
	if code, e, q := ask(t, w.useWorld, `{"name":"b","seed":"5","ahead":7}`); code != http.StatusConflict || strings.Contains(q.Body, "seed") {
		t.Error(code, e, q)
	}

	os.Rename(filepath.Join(a.cfg.ServerDir, "mods", "map.jar"), filepath.Join(a.cfg.ServerDir, "mods", "map.jar.disabled"))
	for _, h := range []http.HandlerFunc{w.renewWorld, w.useWorld} {
		if code, e, _ := ask(t, h, `{"name":"c","new":true,"ahead":3000}`); code != http.StatusUnprocessableEntity || e != errChunky.Error() {
			t.Error("Chunky is switched off:", code, e)
		}
	}
	chunkyJar(t, a, "map.jar")
	os.WriteFile(filepath.Join(a.cfg.ServerDir, "eula.txt"), []byte("eula=false\n"), 0o644)
	if code, e, _ := ask(t, w.renewWorld, `{"ahead":3000}`); code != http.StatusUnprocessableEntity || e != errEULA.Error() {
		t.Error("the server couldn't start:", code, e)
	}
}

func TestRenewJob(t *testing.T) {
	w, a, read := machine(t)
	to := "world before " + time.Now().Format("2006-01-02")
	on := filepath.Join(filepath.Dir(a.cfg.ServerDir), "on")
	renew := func() Op {
		t.Helper()
		_, e, q := ask(t, w.renewWorld, `{"seed":"7"}`)
		if q.Token == "" {
			t.Fatal(e)
		}
		if code, e, _ := ask(t, w.renewWorld, `{"seed":"7","confirm":"`+q.Token+`"}`); code != http.StatusOK {
			t.Fatal(code, e)
		}
		op := w.settle(t)
		if _, err := os.Stat(w.journalFile()); err == nil {
			t.Error("the note about a job under way was left")
		}
		return op
	}

	// Something is in the way of the rename, so the server is back as it was.
	os.WriteFile(on, nil, 0o644)
	props := filepath.Join(a.cfg.ServerDir, "server.properties")
	was := read("server/server.properties")
	a.busy.Lock()
	op := renew()
	a.busy.Unlock()
	if op.Kind != "renew" || op.Error == "" || strings.Contains(op.Error, "old world is safe") || read("calls") != "stop\nstart\n" || read("server/world/level.dat") != "old" || read("server/server.properties") != was {
		t.Fatalf("%+v %q", op, read("calls"))
	}

	// It says it stopped, but it didn't.
	stubborn := filepath.Join(filepath.Dir(on), "stubborn")
	os.WriteFile(stubborn, nil, 0o644)
	if op := renew(); !strings.Contains(op.Error, "nothing was changed") || read("server/world/level.dat") != "old" {
		t.Fatalf("%+v", op)
	}
	os.Remove(stubborn)

	// The usual way.
	os.Remove(filepath.Join(filepath.Dir(on), "calls"))
	if op := renew(); op.Error != "" || op.Note != to || op.Step != "Making the new world" || read("calls") != "stop\nstart\n" || read("server/"+to+"/level.dat") != "old" {
		t.Fatalf("%+v %q", op, read("calls"))
	}
	if b, _ := os.ReadFile(props); !strings.Contains(string(b), "level-seed=7\n") {
		t.Errorf("%s", b)
	}
	if code, e, _ := ask(t, w.renewWorld, `{}`); code != http.StatusUnprocessableEntity || !strings.Contains(e, "no world") {
		t.Error("there's nothing to make again yet:", code, e)
	}

	// Switched off, it stays off.
	os.Remove(on)
	os.Remove(filepath.Join(filepath.Dir(on), "calls"))
	os.MkdirAll(filepath.Join(a.cfg.ServerDir, "world"), 0o755)
	os.WriteFile(filepath.Join(a.cfg.ServerDir, "world", "level.dat"), nil, 0o644)
	if op := renew(); op.Error != "" || op.Note != to+" 2" || read("calls") != "" {
		t.Fatalf("%+v %q", op, read("calls"))
	}
}

func TestFirstStart(t *testing.T) {
	w, a, read := machine(t)
	calls := filepath.Join(filepath.Dir(a.cfg.ServerDir), "calls")
	seed := func() string { return a.props()["level-seed"] }
	start := func(body string) (int, string) {
		t.Helper()
		os.Remove(calls)
		os.Remove(filepath.Join(filepath.Dir(calls), "on"))
		code, e, _ := ask(t, w.power, `{"action":"start"`+body+`}`)
		if code == http.StatusOK {
			if op := w.settle(t); op.Kind != "start" || op.Error != "" || !strings.HasSuffix(read("calls"), "start\n") {
				t.Errorf("%s: %+v %q", body, op, read("calls"))
			}
		}
		return code, e
	}
	if code, _ := start(`,"seed":"2","ahead":3000`); code != http.StatusOK || seed() != "1" {
		t.Error("with a world there, a seed doesn't count", code, seed())
	}
	os.RemoveAll(filepath.Join(a.cfg.ServerDir, "world"))
	if code, _ := start(``); code != http.StatusOK || seed() != "1" {
		t.Error("no seed was given, so it stays", code, seed())
	}
	if code, e := start(`,"seed":"3","ahead":3000`); code != http.StatusUnprocessableEntity || e != errChunky.Error() || seed() != "1" || read("calls") != "" {
		t.Error("without Chunky", code, e, seed(), read("calls"))
	}
	a.savePending(map[string]string{"level-seed": "older"})
	if code, _ := start(`,"seed":"4"`); code != http.StatusOK || seed() != "4" {
		t.Error("a seed", code, seed())
	}
	if code, _ := start(`,"seed":""`); code != http.StatusOK || seed() != "" {
		t.Error("an empty seed", code, seed())
	}
}

func TestInterruptedChangeOfWorlds(t *testing.T) {
	w, _, read := machine(t)
	for _, on := range []bool{true, false} {
		b, _ := json.Marshal(journal{What: "worlds", Name: "world", WasRunning: on})
		os.WriteFile(w.journalFile(), b, 0o600)
		w.finishInterrupted()
		if op := w.settle(t); !strings.Contains(op.Error, "worlds") {
			t.Errorf("%+v", op)
		}
		if _, err := os.Stat(w.journalFile()); err == nil {
			t.Error("it would do that again next time")
		}
	}
	if read("calls") != "start\n" {
		t.Errorf("%q", read("calls"))
	}
}

func TestUndoSaysWhatItReaches(t *testing.T) {
	for _, c := range []struct {
		s    *AgentState
		want string
	}{
		{nil, "Everything goes back"},
		{&AgentState{World: "world", Restore: &Restore{Scope: "world", World: "world"}}, "restore is lost."},
		{&AgentState{World: "world", Restore: &Restore{Scope: "world"}}, "restore is lost."},
		{&AgentState{World: "world", Restore: &Restore{Scope: "all"}}, "worlds that were added since."},
		{&AgentState{World: "world", Restore: &Restore{Scope: "world", World: "world before 2026-03-09"}}, "The world in use stays as it is."},
	} {
		if got := undoes(c.s); !strings.Contains(got, c.want) {
			t.Errorf("%q", got)
		}
	}
}
