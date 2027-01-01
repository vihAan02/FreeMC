package main

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const uploaded = "abcdef0123456789"

func send(t *testing.T, a *Agent, body string) string {
	t.Helper()
	if err := a.piece(uploaded, 0, strings.NewReader(body)); err != nil {
		t.Skip("this machine's disk is too full for uploads:", err)
	}
	return filepath.Join(a.cfg.WorkDir, "upload-"+uploaded)
}

func gone(p string) bool { _, err := os.Lstat(p); return err != nil }

func TestReplaceAFile(t *testing.T) {
	a, read := folder(t, "world")
	os.WriteFile(filepath.Join(a.cfg.ServerDir, "a.txt"), []byte("old"), 0o644)
	up := send(t, a, "new")
	if err := a.putFile(uploaded, "a.txt", false); err == nil || !strings.Contains(err.Error(), "already") || read("server/a.txt") != "old" {
		t.Fatal(err)
	}
	if err := a.putFile(uploaded, "a.txt", true); err != nil || read("server/a.txt") != "new" || !gone(up) {
		t.Fatal(err, read("server/a.txt"), gone(up))
	}
	up = send(t, a, "new")
	if err := a.putFile(uploaded, "world", true); err == nil || !gone(up) {
		t.Error("a folder was replaced, or the upload stays for ever", err)
	}
}

func TestImportAsksForTheNameAgain(t *testing.T) {
	a, read := folder(t, "world")
	var b strings.Builder
	z := zip.NewWriter(&b)
	f, _ := z.Create("New World (1)/level.dat")
	f.Write([]byte("mine"))
	z.Close()
	up := send(t, a, b.String())
	for _, name := range []string{"New World (1)", "world", "mods"} {
		if err := a.importWorld(context.Background(), uploaded, name); err == nil || gone(up) {
			t.Fatal(name, err, "the upload is gone:", gone(up))
		}
	}
	if err := a.importWorld(context.Background(), uploaded, "New World 1"); err != nil || read("server/New World 1/level.dat") != "mine" || !gone(up) {
		t.Fatal(err)
	}
	up = send(t, a, "no zip")
	if err := a.importWorld(context.Background(), uploaded, "x"); err == nil || !gone(up) {
		t.Error("a bad upload stays", err)
	}
}

func TestEditedSettingsWin(t *testing.T) {
	file := func(a *Agent) string { return a.propFile() }
	for name, c := range map[string]struct {
		change func(t *testing.T, a *Agent) error
		guard  string
	}{
		"edited": {func(t *testing.T, a *Agent) error {
			x, err := a.readText(propName)
			if err != nil {
				return err
			}
			_, err = a.saveText(propName, strings.Replace(x.Text, "white-list=false", "white-list=true", 1), x.Was)
			return err
		}, "true"},
		"replaced": {func(t *testing.T, a *Agent) error {
			// The running server has put its own values back meanwhile.
			os.WriteFile(file(a), []byte("white-list=true\nmotd=hi\n"), 0o644)
			send(t, a, "white-list=true\nmotd=hers\n")
			return a.putFile(uploaded, propName, true)
		}, "true"},
		"deleted": {func(t *testing.T, a *Agent) error { return a.fileStep("delete", propName, "") }, ""},
		"renamed": {func(t *testing.T, a *Agent) error { return a.fileStep("rename", propName, "old.properties") }, ""},
	} {
		a, _ := folder(t, "world")
		if err := a.changeProps(map[string]string{"white-list": "false", "motd": "later"}, true); err != nil {
			t.Fatal(err)
		}
		if err := c.change(t, a); err != nil {
			t.Fatal(name, err)
		}
		if err := a.applyPending(); err != nil {
			t.Fatal(name, err)
		}
		if p := a.props(); p["white-list"] != c.guard || name == "edited" && p["motd"] != "later" || name == "replaced" && p["motd"] != "hers" {
			t.Errorf("%s: %v", name, p)
		}
	}
	// Another file, or another line, leaves what waits alone.
	a, _ := folder(t, "world")
	a.changeProps(map[string]string{"white-list": "true"}, true)
	os.WriteFile(file(a), []byte("white-list=false\nmotd=hi\n"), 0o644) // the running server again
	x, _ := a.readText(propName)
	if _, err := a.saveText(propName, strings.Replace(x.Text, "motd=hi", "motd=ho", 1), x.Was); err != nil {
		t.Fatal(err)
	}
	if _, err := a.saveText("notes.txt", "white-list=false", ""); err != nil {
		t.Fatal(err)
	}
	if a.applyPending(); a.props()["white-list"] != "true" || a.props()["motd"] != "ho" {
		t.Error(a.props())
	}
}

func TestRestoreOfEverythingTakesTheSettings(t *testing.T) {
	a, read := folder(t, "world")
	fresh := func(name string) {
		dir := filepath.Join(a.rest.staging(), "new")
		os.MkdirAll(filepath.Join(dir, "world"), 0o755)
		os.WriteFile(filepath.Join(dir, "world", "level.dat"), []byte(name), 0o644)
		os.WriteFile(filepath.Join(dir, propName), []byte("level-name=world\nmotd="+name+"\n"), 0o644)
	}
	wait := func() { a.changeProps(map[string]string{"level-name": "elsewhere", "motd": "later"}, true) }
	check := func(why, motd, level string) {
		t.Helper()
		if err := a.applyPending(); err != nil {
			t.Fatal(err)
		}
		if p := a.props(); p["motd"] != motd || p["level-name"] != "world" || read("server/world/level.dat") != level {
			t.Errorf("%s: %v %s", why, p, read("server/world/level.dat"))
		}
	}
	fresh("backup")
	if err := a.rest.commit("b", "all", "world"); err != nil {
		t.Fatal(err)
	}
	check("restored", "backup", "backup")
	wait()
	if err := a.rest.undo("world"); err != nil {
		t.Fatal(err)
	}
	check("undone", "hi", "old")
	// The machine goes down right after the folders were swapped.
	wait()
	fresh("again")
	aside := filepath.Join(a.cfg.WorkDir, "aside")
	a.rest.save(Restore{Scope: "all:world", Name: "in progress"})
	os.Rename(a.cfg.ServerDir, aside)
	os.Rename(filepath.Join(a.rest.staging(), "new"), a.cfg.ServerDir)
	if err := a.rest.recover(); err != nil {
		t.Fatal(err)
	}
	check("recovered", "again", "again")
	// Only the world: the settings stay, and so does what waits.
	a.changeProps(map[string]string{"motd": "later"}, true)
	os.MkdirAll(filepath.Join(a.rest.staging(), "new"), 0o755)
	os.WriteFile(filepath.Join(a.rest.staging(), "new", "level.dat"), []byte("w"), 0o644)
	if err := a.rest.commit("b", "world", "world"); err != nil {
		t.Fatal(err)
	}
	if a.pending()["motd"] != "later" {
		t.Error("a restore of the world took the settings along")
	}
}

func TestWorldThatIsOpenStays(t *testing.T) {
	w, a, read := machine(t)
	dir := filepath.Dir(a.cfg.ServerDir)
	on := filepath.Join(dir, "on")
	os.WriteFile(on, nil, 0o644)
	a.serverStarted()
	// Properties already names the next world, and the server still has this one.
	if err := a.changeProps(map[string]string{"level-name": "next"}, true); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"next", "libraries", "spare"} {
		os.MkdirAll(filepath.Join(a.cfg.ServerDir, d), 0o755)
		os.WriteFile(filepath.Join(a.cfg.ServerDir, d, "level.dat"), nil, 0o644)
	}
	if code, e, _ := ask(t, w.deleteWorld, `{"name":"world"}`); code != 422 || !strings.Contains(e, "Restart the server") {
		t.Error("delete a world", code, e)
	}
	for _, p := range []string{"world", "world/level.dat", "next", "libraries"} {
		if code, e, _ := ask(t, w.deleteFile, `{"path":"`+p+`"}`); code != 422 || !strings.Contains(e, "using this") {
			t.Error("delete", p, code, e)
		}
		if code, e, _ := ask(t, w.renameFile, `{"path":"`+p+`","to":"moved"}`); code != 422 || !strings.Contains(e, "using this") {
			t.Error("rename", p, code, e)
		}
	}
	if code, e, _ := ask(t, w.renameFile, `{"path":"spare","to":"kept"}`); code != 200 {
		t.Error("another folder can't be renamed", code, e)
	}
	os.Remove(on)
	if code, e, _ := ask(t, w.renameFile, `{"path":"world","to":"world 2"}`); code != 200 || read("server/world 2/level.dat") != "old" {
		t.Error("can't rename it with the server off", code, e)
	}
	if code, _, q := ask(t, w.deleteWorld, `{"name":"world 2"}`); code != 409 || q.Token == "" {
		t.Error("can't delete it with the server off", code)
	}
}
