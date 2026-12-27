package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// shop is a stand-in for Modrinth.
type shop struct {
	mu    sync.Mutex
	all   []mrVersion // newest first
	jars  map[string][]byte
	away  bool
	noJar string // a file whose download fails
}

func jarOf(id, version, env string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("fabric.mod.json")
	json.NewEncoder(w).Encode(map[string]any{"schemaVersion": 1, "id": id, "name": strings.ToUpper(id), "version": version, "environment": env})
	z.Close()
	return b.Bytes()
}

// pid makes a project's name on Modrinth from a mod's id.
func pid(id string) string { return (id + "00000000")[:8] }

func (s *shop) sell(id, version, jar, word string, needs ...string) mrVersion {
	b := jarOf(id, version, jar)
	h := sha512.Sum512(b)
	file := id + "-" + version + ".jar"
	v := mrVersion{ID: (version + id + "vvvvvvvv")[:8], ProjectID: pid(id), VersionNumber: version, VersionType: "release", GameVersions: []string{"26.4.1"}, Environment: word}
	v.ID = strings.ReplaceAll(v.ID, ".", "x")
	v.Files = []mrFile{{Hashes: map[string]string{"sha512": hex.EncodeToString(h[:])}, URL: modrinthCDN + "/data/" + pid(id) + "/versions/" + v.ID + "/" + file, Filename: file, Primary: true, Size: int64(len(b))}}
	for _, n := range needs {
		v.Dependencies = append(v.Dependencies, struct {
			ProjectID string `json:"project_id"`
			VersionID string `json:"version_id"`
			Type      string `json:"dependency_type"`
		}{pid(n), "", "required"})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all, s.jars[v.Files[0].URL] = append([]mrVersion{v}, s.all...), b
	return v
}

func (s *shop) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away {
		return nil, errors.New("offline")
	}
	say := func(code int, b []byte) (*http.Response, error) {
		return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
	}
	answer := func(v any) (*http.Response, error) { b, _ := json.Marshal(v); return say(200, b) }
	if b, ok := s.jars[r.URL.String()]; ok && path.Base(r.URL.Path) != s.noJar {
		return say(200, b)
	}
	p, ok := strings.CutPrefix(r.URL.Path, "/v2")
	if !ok || r.URL.Host != "api.modrinth.com" {
		return say(404, nil)
	}
	var in struct{ Hashes []string }
	if r.Body != nil {
		json.NewDecoder(r.Body).Decode(&in)
	}
	got := map[string]mrVersion{}
	switch {
	case p == "/version_files" || p == "/version_files/update":
		for _, v := range s.all {
			if h := v.Files[0].Hashes["sha512"]; slices.Contains(in.Hashes, h) {
				got[h] = v
				if p == "/version_files/update" {
					got[h] = s.all[slices.IndexFunc(s.all, func(n mrVersion) bool { return n.ProjectID == v.ProjectID })]
				}
			}
		}
		return answer(got)
	case p == "/projects":
		out := []map[string]string{}
		for _, v := range s.all {
			out = append(out, map[string]string{"id": v.ProjectID, "title": "The " + v.ProjectID})
		}
		return answer(out)
	case strings.HasPrefix(p, "/project/"):
		out := []mrVersion{}
		for _, v := range s.all {
			if v.ProjectID == strings.Split(p, "/")[2] && slices.Contains(v.GameVersions, "26.4.1") {
				out = append(out, v)
			}
		}
		return answer(out)
	}
	return say(404, nil)
}

func testAgent(t *testing.T) (*Agent, *shop) {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{ServerDir: filepath.Join(dir, "server"), WorkDir: filepath.Join(dir, "work"), PackDir: filepath.Join(dir, "pack"), Versions: filepath.Join(dir, "server.conf"), PackRepo: "o/r"}
	os.MkdirAll(filepath.Join(cfg.ServerDir, "mods"), 0o755)
	os.MkdirAll(cfg.WorkDir, 0o755)
	os.WriteFile(cfg.Versions, []byte("MC_VERSION=\"26.4.1\"\nLOADER_VERSION=\"0.20.1\"\n"), 0o644)
	s := &shop{jars: map[string][]byte{}}
	was := modrinthHTTP
	modrinthHTTP = &http.Client{Transport: s}
	t.Cleanup(func() { modrinthHTTP = was })
	return newAgent(cfg), s
}

// put places a jar in the folder by hand, as a file app would.
func (a *Agent) put(t *testing.T, file string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(a.mods.dir, file), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (a *Agent) upload(t *testing.T, file string, b []byte, replace string, anyway bool) (map[string]any, error) {
	t.Helper()
	tmp := filepath.Join(a.cfg.WorkDir, "upload-test")
	os.WriteFile(tmp, b, 0o600)
	v, _, err := a.add(context.Background(), tmp, file, replace, anyway)
	os.Remove(tmp)
	m, _ := v.(map[string]any)
	return m, err
}

func (a *Agent) write(t *testing.T) {
	t.Helper()
	if _, _, err := a.writePack(context.Background(), change{}); err != nil {
		t.Fatal(err)
	}
}

// picture is the folder and the list in one line each.
func (a *Agent) picture(t *testing.T) string {
	t.Helper()
	mods, err := a.mods.list()
	if err != nil {
		t.Fatal(err)
	}
	folder, list := []string{}, []string{}
	for _, m := range mods {
		folder = append(folder, m.disk())
	}
	p, err := a.readPack()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		list = append(list, path.Base(f.Path)+":"+placeIn(f.Env))
	}
	slices.Sort(folder)
	return strings.Join(folder, " ") + " | " + strings.Join(list, " ")
}

func (a *Agent) expect(t *testing.T, want string) {
	t.Helper()
	if got := a.picture(t); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if left, _ := filepath.Glob(filepath.Join(a.cfg.WorkDir, "*")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestPlaces(t *testing.T) {
	for _, c := range [][3]string{
		{"client", "server_only", forPlayers}, {"client", "", forPlayers},
		{"universal", "client_only", forPlayers}, {"universal", "client_only_server_optional", forPlayers}, {"universal", "singleplayer_only", forPlayers}, {"server", "client_only", forPlayers},
		{"universal", "server_only", forServer}, {"universal", "dedicated_server_only", forServer}, {"universal", "server_only_client_optional", forServer},
		{"universal", "client_and_server", forBoth}, {"server", "client_and_server", forBoth}, {"universal", "client_or_server", forBoth}, {"universal", "client_or_server_prefers_both", forBoth},
		{"server", "", forServer}, {"server", "unknown", forServer}, {"universal", "", forBoth}, {"unknown", "something new", forBoth},
	} {
		if got := placeOf(c[0], c[1]); got != c[2] {
			t.Errorf("jar %q, Modrinth %q: %s, not %s", c[0], c[1], got, c[2])
		}
	}
	for _, p := range []string{forPlayers, forServer, forBoth} {
		if placeIn(envOf(p)) != p {
			t.Error(p)
		}
	}
}

func TestUploadsAreSorted(t *testing.T) {
	a, s := testAgent(t)
	s.sell("map", "1", "client", "client_only")
	s.sell("pregen", "1", "*", "server_only")
	s.sell("wood", "1", "*", "client_and_server")
	for _, c := range [][2]string{{"map", forPlayers}, {"pregen", forServer}, {"wood", forBoth}} {
		r, err := a.upload(t, c[0]+"-1.jar", jarOf(c[0], "1", map[string]string{"map": "client"}[c[0]]+strings.Repeat("*", btoi(c[0] != "map"))), "", false)
		if err != nil || r["place"] != c[1] || r["file"] != c[0]+"-1.jar" {
			t.Fatalf("%s: %v, %v", c[0], r, err)
		}
	}
	const all = "pregen-1.jar wood-1.jar | map-1.jar:players pregen-1.jar:server wood-1.jar:both"
	a.expect(t, all)

	// The same files again change nothing and ask nothing.
	for _, f := range []string{"map", "wood"} {
		env := "*"
		if f == "map" {
			env = "client"
		}
		if r, err := a.upload(t, "again.jar", jarOf(f, "1", env), "", false); err != nil || r["file"] != f+"-1.jar" {
			t.Fatal(r, err)
		}
	}
	a.expect(t, all)

	// Players couldn't get this one from anywhere.
	if _, err := a.upload(t, "secret.jar", jarOf("secret", "1", "client"), "", false); err == nil || !strings.Contains(err.Error(), "Modrinth") {
		t.Fatal(err)
	}
	a.expect(t, all)
	// This one the server can still use, and the page says that friends can't.
	if r, err := a.upload(t, "own.jar", jarOf("own", "1", "*"), "", false); err != nil || r["place"] != forBoth {
		t.Fatal(r, err)
	}
	if st := a.packState(); !slices.Equal(st.Missing, []string{"own.jar"}) || len(st.Extras) != 1 || st.Extras[0].Name != "The "+pid("map") || st.Count != 2 {
		t.Fatalf("%+v", st)
	}
	for name, b := range map[string][]byte{"broken.jar": []byte("no jar"), "../x.jar": jarOf("x", "1", "*"), "x.zip": jarOf("x", "1", "*")} {
		if _, err := a.upload(t, name, b, "", false); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	a.expect(t, "own.jar pregen-1.jar wood-1.jar | map-1.jar:players pregen-1.jar:server wood-1.jar:both")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestUploadAsksFirst(t *testing.T) {
	a, s := testAgent(t)
	s.sell("wood", "1", "*", "client_and_server")
	s.sell("map", "1", "client", "client_only")
	for _, f := range []string{"wood", "map"} {
		if _, err := a.install(context.Background(), pid(f)); err != nil {
			t.Fatal(err)
		}
	}
	a.expect(t, "wood-1.jar | map-1.jar:players wood-1.jar:both")
	s.sell("wood", "2", "*", "client_and_server")
	s.sell("map", "2", "client", "client_only")
	for _, c := range [][2]string{{"wood", "*"}, {"map", "client"}} {
		b := jarOf(c[0], "2", c[1])
		r, err := a.upload(t, "x.jar", b, "", false)
		if h, ok := r["have"].(Mod); err != nil || !ok || h.File != c[0]+"-1.jar" || h.Version != "1" {
			t.Fatalf("%v, %v", r, err)
		}
		if _, err := a.upload(t, c[0]+"-2.jar", b, c[0]+"-1.jar", false); err != nil {
			t.Fatal(err)
		}
	}
	a.expect(t, "wood-2.jar | map-2.jar:players wood-2.jar:both")

	old := s.sell("stone", "1", "*", "client_and_server")
	s.mu.Lock()
	for i := range s.all {
		if s.all[i].ID == old.ID {
			s.all[i].GameVersions = []string{"25.1", "25.2"}
		}
	}
	s.mu.Unlock()
	b := jarOf("stone", "1", "*")
	r, err := a.upload(t, "stone-1.jar", b, "", false)
	if w, ok := r["wrong"].(map[string]any); err != nil || !ok || w["server"] != "26.4.1" || !slices.Equal(w["wants"].([]string), []string{"25.1", "25.2"}) {
		t.Fatalf("%v, %v", r, err)
	}
	a.expect(t, "wood-2.jar | map-2.jar:players wood-2.jar:both")
	if r, err := a.upload(t, "stone-1.jar", b, "", true); err != nil || r["place"] != forBoth {
		t.Fatal(r, err)
	}
	a.expect(t, "stone-1.jar wood-2.jar | map-2.jar:players stone-1.jar:both wood-2.jar:both")
}

// The next version of a mod can belong somewhere else.
func TestReplaceAcrossPlaces(t *testing.T) {
	a, s := testAgent(t)
	s.sell("hud", "1", "*", "")
	if _, err := a.upload(t, "hud-1.jar", jarOf("hud", "1", "*"), "", false); err != nil {
		t.Fatal(err)
	}
	s.sell("hud", "2", "client", "client_only")
	if r, err := a.upload(t, "hud-2.jar", jarOf("hud", "2", "client"), "hud-1.jar", false); err != nil {
		t.Fatal(r, err)
	}
	if p := a.picture(t); strings.Contains(p, "hud-1") || strings.Count(p, "hud-2") != 1 {
		t.Fatal(p)
	}
}

func TestNeededModsComeAlong(t *testing.T) {
	a, s := testAgent(t)
	s.sell("api", "1", "*", "client_and_server")
	s.sell("menu", "1", "client", "client_only", "api")
	s.sell("wood", "1", "*", "client_and_server", "api")
	got, err := a.install(context.Background(), pid("menu"))
	if err != nil || !slices.Equal(got, []string{"menu-1.jar", "api-1.jar"}) {
		t.Fatal(got, err)
	}
	a.picture(t)
	if _, err := a.install(context.Background(), pid("menu")); !errors.Is(err, errHere) {
		t.Fatal(err)
	}
	if _, err := a.install(context.Background(), pid("wood")); err != nil {
		t.Fatal(err)
	}
	a.expect(t, "api-1.jar wood-1.jar | api-1.jar:both menu-1.jar:players wood-1.jar:both")

	// One that can't be had means that nothing is added.
	s.sell("castle", "1", "*", "client_and_server", "bricks")
	if _, err := a.install(context.Background(), pid("castle")); err == nil || !strings.Contains(err.Error(), "it needs") {
		t.Fatal(err)
	}
	s.sell("bricks", "1", "*", "client_and_server")
	s.mu.Lock()
	s.noJar = "bricks-1.jar"
	s.mu.Unlock()
	if _, err := a.install(context.Background(), pid("castle")); err == nil {
		t.Fatal("half of it was added")
	}
	a.expect(t, "api-1.jar wood-1.jar | api-1.jar:both menu-1.jar:players wood-1.jar:both")
}

func TestFailureChangesNothing(t *testing.T) {
	a, s := testAgent(t)
	s.sell("wood", "1", "*", "client_and_server")
	s.sell("map", "1", "client", "client_only")
	for _, f := range []string{"wood", "map"} {
		if _, err := a.install(context.Background(), pid(f)); err != nil {
			t.Fatal(err)
		}
	}
	const was = "wood-1.jar | map-1.jar:players wood-1.jar:both"
	s.sell("wood", "2", "*", "client_and_server")
	s.sell("map", "2", "client", "client_only")
	// The list can't be written, because a folder is in the way.
	os.MkdirAll(a.packPath()+".new", 0o755)
	if _, err := a.update(context.Background(), []string{"wood-1.jar", "map-1.jar"}); err == nil {
		t.Fatal("it says it worked")
	}
	a.expect(t, was)
	os.Remove(a.packPath() + ".new")
	s.mu.Lock()
	s.noJar = "wood-2.jar"
	s.mu.Unlock()
	if _, err := a.update(context.Background(), []string{"wood-1.jar", "map-1.jar"}); err == nil {
		t.Fatal("it says it worked")
	}
	a.expect(t, was)
	s.mu.Lock()
	s.noJar, s.away = "", true
	s.mu.Unlock()
	if _, _, err := a.writePack(context.Background(), change{drop: "map-1.jar"}); err != nil {
		t.Fatal("removing needs no answer from Modrinth when the jars are known:", err)
	}
	a.expect(t, "wood-1.jar | wood-1.jar:both")
	s.mu.Lock()
	s.away = false
	s.mu.Unlock()
	if done, err := a.update(context.Background(), []string{"wood-1.jar"}); err != nil || len(done) != 1 {
		t.Fatal(done, err)
	}
	a.expect(t, "wood-2.jar | wood-2.jar:both")
}

func (s *shop) entry(id string, place string) packFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.all {
		if v.ProjectID == pid(id) {
			return entry(v.Files[0], envOf(place))
		}
	}
	panic(id)
}

func packFolder(t *testing.T, settings string, files ...packFile) string {
	t.Helper()
	dir := t.TempDir()
	b, _ := json.Marshal(packIndex{FormatVersion: 1, Game: "minecraft", VersionID: "1", Name: "my-server", Dependencies: map[string]string{"minecraft": "26.4.1", "fabric-loader": "0.20.1"}, Files: files})
	os.WriteFile(filepath.Join(dir, "modrinth.index.json"), b, 0o644)
	if settings != "" {
		os.WriteFile(filepath.Join(dir, "installer.json"), []byte(settings), 0o644)
	}
	return dir
}

func TestTakeOver(t *testing.T) {
	ctx := context.Background()
	a, s := testAgent(t)
	s.sell("pregen", "1", "*", "client_and_server") // its author says both, the owner says server
	s.sell("wood", "1", "*", "client_and_server")
	s.sell("map", "1", "client", "client_only")
	s.sell("zoom", "1", "client", "client_only")
	a.put(t, "pregen-1.jar", jarOf("pregen", "1", "*"))
	a.put(t, "wood-1.jar", jarOf("wood", "1", "*"))
	a.write(t) // the helper's own guess comes first
	a.expect(t, "pregen-1.jar wood-1.jar | pregen-1.jar:both wood-1.jar:both")
	if p, err := a.packFiles(ctx); err != nil || p.Had == nil || len(p.Had) != 0 {
		t.Fatal(p.Had, err)
	}

	from := packFolder(t, `{"id":"my-server","home":"https://friends.example.com/","server":{"name":"my-server","address":""}}`, s.entry("pregen", forServer), s.entry("wood", forBoth), s.entry("map", forPlayers), s.entry("zoom", forPlayers))
	if _, err := a.takeOver(ctx, from, true); err != nil {
		t.Fatal(err)
	}
	const all = "pregen-1.jar wood-1.jar | map-1.jar:players pregen-1.jar:server wood-1.jar:both zoom-1.jar:players"
	a.expect(t, all)
	if page, latest := a.packPage(); page != "https://friends.example.com" || latest != "https://friends.example.com/latest.json" {
		t.Fatal(page, latest)
	}
	a.write(t)
	a.expect(t, all)

	// What the owner does from here on stays, also when the helper is updated.
	if err := a.setPackServer(packServer{"my-server", "play.example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.writePack(ctx, change{drop: "zoom-1.jar"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.takeOver(ctx, from, true); err != nil {
		t.Fatal(err)
	}
	const less = "pregen-1.jar wood-1.jar | map-1.jar:players pregen-1.jar:server wood-1.jar:both"
	a.expect(t, less)
	if _, _, srv := a.packSettings(); srv.Address != "play.example.com" {
		t.Fatal(srv)
	}
	p, err := a.packFiles(ctx)
	if want := []string{pid("map"), pid("zoom")}; err != nil || !slices.Equal(p.Had, want) {
		t.Fatal(p.Had, err)
	}
	// Off and on again, and a new version: still only for the server.
	s.sell("pregen", "2", "*", "client_and_server")
	for _, on := range []bool{false, true} {
		if err := a.mods.enable("pregen-1.jar", on); err != nil {
			t.Fatal(err)
		}
		a.write(t)
	}
	if _, err := a.update(ctx, []string{"pregen-1.jar"}); err != nil {
		t.Fatal(err)
	}
	a.expect(t, "pregen-2.jar wood-1.jar | map-1.jar:players pregen-2.jar:server wood-1.jar:both")

	bad := s.entry("map", forPlayers)
	elsewhere, outside, unhashed, nobody := bad, bad, bad, bad
	elsewhere.Downloads = []string{"https://evil.example/map.jar"}
	outside.Path = "mods/../config/x.jar"
	unhashed.Hashes = map[string]string{"sha512": "x"}
	nobody.Env = map[string]string{"client": "unsupported", "server": "unsupported"}
	was := a.picture(t)
	for i, files := range [][]packFile{{elsewhere}, {outside}, {unhashed}, {nobody}, {bad, bad}, {}} {
		if _, err := a.takeOver(ctx, packFolder(t, "", files...), false); err == nil {
			t.Errorf("list %d was accepted", i)
		}
	}
	for _, settings := range []string{"{", `{"id":"../x"}`, `{"home":"http://x.example"}`, `{"home":"https://x.example/\" evil"}`, `{"server":{"name":"x","address":"a b"}}`} {
		if _, err := a.takeOver(ctx, packFolder(t, settings, bad), false); err == nil {
			t.Errorf("%s was accepted", settings)
		}
	}
	a.expect(t, was)
}

// The list in this repository, on a server that was set up with its server mods.
func TestTakeOverTheRealList(t *testing.T) {
	const from = "../installer/pack"
	b, err := os.ReadFile(from + "/modrinth.index.json")
	if err != nil {
		t.Skip("the installer isn't beside this folder")
	}
	var real packIndex
	if err := json.Unmarshal(b, &real); err != nil {
		t.Fatal(err)
	}
	a, s := testAgent(t)
	mc := real.Dependencies["minecraft"]
	os.WriteFile(a.cfg.Versions, fmt.Appendf(nil, "MC_VERSION=%q\nLOADER_VERSION=%q\n", mc, real.Dependencies["fabric-loader"]), 0o644)
	a.known, a.hashes = map[string]mrVersion{}, map[string]string{}
	n := 0
	for _, f := range real.Files {
		v := mrVersion{ID: "aaaaaaaa", ProjectID: f.project(), VersionNumber: "1", GameVersions: []string{mc}, Environment: "client_and_server",
			Files: []mrFile{{Hashes: f.Hashes, URL: f.Downloads[0], Filename: path.Base(f.Path), Primary: true, Size: f.FileSize}}}
		s.all = append(s.all, v)
		if f.Env["server"] == "unsupported" {
			continue
		}
		n++
		a.put(t, path.Base(f.Path), jarOf(fmt.Sprint("m", n), "1", "*"))
	}
	mods, _ := a.mods.list()
	for _, m := range mods {
		for _, f := range real.Files {
			if path.Base(f.Path) == m.File {
				a.hashes[fmt.Sprintf("%s|%d|%d", m.File, m.Size, m.modified.UnixNano())] = f.Hashes["sha512"]
			}
		}
	}
	a.write(t)
	all, forPlayers := len(real.Files), len(real.Files)-n
	if p, _ := a.readPack(); len(p.Files) != n {
		t.Fatalf("the server starts with %d mods", len(p.Files))
	}
	for range 2 {
		if _, err := a.takeOver(context.Background(), from, false); err != nil {
			t.Fatal(err)
		}
		a.write(t)
		p, _ := a.readPack()
		if len(p.Files) != all || len(p.playersOnly()) != forPlayers {
			t.Fatalf("%d mods, %d for players only", len(p.Files), len(p.playersOnly()))
		}
		for _, f := range p.Files {
			i := slices.IndexFunc(real.Files, func(x packFile) bool { return x.Path == f.Path })
			if i < 0 || placeIn(real.Files[i].Env) != placeIn(f.Env) || real.Files[i].Hashes["sha512"] != f.Hashes["sha512"] {
				t.Errorf("%s changed: %v", f.Path, f.Env)
			}
		}
	}
	if got, _ := a.packFiles(context.Background()); len(got.Had) != forPlayers {
		t.Error(len(got.Had))
	}
}

// The repository always has a list, and a server may run another Minecraft.
func TestTakeOverForAnotherMinecraft(t *testing.T) {
	a, _ := testAgent(t)
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "modrinth.index.json"), []byte(`{"formatVersion":1,"game":"minecraft","name":"x","dependencies":{"minecraft":"1.21.11"},"files":[{}]}`), 0o644)
	os.WriteFile(filepath.Join(folder, "installer.json"), []byte(`{"id":"ours","home":"https://ours.example"}`), 0o644)
	if _, err := a.takeOver(context.Background(), folder, false); err == nil {
		t.Error("a list for another Minecraft was accepted")
	}
	said, err := a.takeOver(context.Background(), folder, true)
	if err != nil || !strings.Contains(said, "1.21.11") {
		t.Errorf("got %q, %v", said, err)
	}
	if id, home, _ := a.packSettings(); id != "ours" || home != "https://ours.example" {
		t.Errorf("the settings weren't taken over: %q, %q", id, home)
	}
}

func TestManyAtOnce(t *testing.T) {
	a, s := testAgent(t)
	for i := range 8 {
		s.sell(fmt.Sprint("mod", i), "1", "client", "client_only")
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := a.install(context.Background(), pid(fmt.Sprint("mod", i))); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			a.writePack(context.Background(), change{})
			a.packState()
		}()
	}
	wg.Wait()
	if p, _ := a.readPack(); len(p.playersOnly()) != 8 {
		t.Fatalf("%d of 8 are there", len(p.playersOnly()))
	}
}

// The page gets these answers word for word.
func TestAnswersForThePage(t *testing.T) {
	a, s := testAgent(t)
	s.sell("map", "1", "client", "client_only")
	h := a.routes()
	ask := func(method, to, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, to, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	if code, _ := ask("POST", "/mods/install", `{"project":"`+pid("map")+`"}`); code != 200 {
		t.Fatal(code)
	}
	code, m := ask("GET", "/pack/files", "")
	if code != 200 || m["index"] == nil || m["server"] == nil || fmt.Sprint(m["had"]) != "["+pid("map")+"]" {
		t.Fatal(code, m)
	}
	code, m = ask("GET", "/pack", "")
	if code != 200 || m["links"] != nil || len(m["extras"].([]any)) != 1 {
		t.Fatal(code, m)
	}
	if code, _ = ask("POST", "/mods/drop", `{"file":"map-1.jar"}`); code != 200 {
		t.Fatal(code)
	}
	a.expect(t, " | ")
}

func (a *Agent) setVersions(mc string) {
	os.WriteFile(a.cfg.Versions, []byte("MC_VERSION=\""+mc+"\"\nLOADER_VERSION=\"0.20.1\"\n"), 0o644)
}

func TestReplaceWithOneThatNeedsAnother(t *testing.T) {
	a, s := testAgent(t)
	s.sell("hud", "1", "*", "")
	if _, err := a.upload(t, "hud-1.jar", jarOf("hud", "1", "*"), "", false); err != nil {
		t.Fatal(err)
	}
	s.sell("lib", "1", "client", "client_only")
	s.sell("hud", "2", "client", "client_only", "lib")
	if _, err := a.upload(t, "hud-2.jar", jarOf("hud", "2", "client"), "hud-1.jar", false); err != nil {
		t.Fatal(err)
	}
	a.expect(t, " | hud-2.jar:players lib-1.jar:players")
}

// Friends keep a mod whatever happens to a jar of it on the server.
func TestFriendsKeepTheirMods(t *testing.T) {
	ctx := context.Background()
	a, s := testAgent(t)
	s.sell("map", "1", "client", "client_only")
	s.sell("yacl", "1", "*", "client_and_server")
	s.sell("wood", "1", "*", "client_and_server", "yacl")
	s.sell("tree", "1", "*", "client_and_server")
	a.put(t, "tree-1.jar", jarOf("tree", "1", "*"))
	a.put(t, "map-1.jar.disabled", jarOf("map", "1", "client"))
	if _, err := a.takeOver(ctx, packFolder(t, "", s.entry("map", forPlayers), s.entry("yacl", forPlayers), s.entry("tree", forBoth)), true); err != nil {
		t.Fatal(err)
	}
	const start = "map-1.jar.disabled tree-1.jar | map-1.jar:players tree-1.jar:both yacl-1.jar:players"
	a.expect(t, start)
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		a.write(t)
	}
	do(a.mods.enable("map-1.jar", true))
	a.expect(t, "map-1.jar tree-1.jar | map-1.jar:both tree-1.jar:both yacl-1.jar:players")
	do(a.mods.enable("map-1.jar", false))
	a.expect(t, start)
	do(a.mods.enable("map-1.jar", true))
	do(a.mods.remove("map-1.jar"))
	const rest = "tree-1.jar | map-1.jar:players tree-1.jar:both yacl-1.jar:players"
	a.expect(t, rest)

	// A server mod needs one that only players had until then.
	if _, err := a.install(ctx, pid("wood")); err != nil {
		t.Fatal(err)
	}
	a.expect(t, "tree-1.jar wood-1.jar yacl-1.jar | map-1.jar:players tree-1.jar:both wood-1.jar:both yacl-1.jar:both")
	do(a.mods.remove("wood-1.jar"))
	do(a.mods.remove("yacl-1.jar"))
	a.expect(t, rest)
	// It can still be removed for good, and a mod for both sides goes at once.
	if _, _, err := a.writePack(ctx, change{drop: "yacl-1.jar"}); err != nil {
		t.Fatal(err)
	}
	do(a.mods.remove("tree-1.jar"))
	a.expect(t, " | map-1.jar:players")
}

func TestNeededModIsOff(t *testing.T) {
	for _, c := range [][2]string{{"*", "client_and_server"}, {"client", "client_only"}} {
		a, s := testAgent(t)
		s.sell("api", "1", "*", "client_and_server")
		s.sell("wood", "1", c[0], c[1], "api")
		a.put(t, "api-1.jar.disabled", jarOf("api", "1", "*"))
		if _, err := a.install(context.Background(), pid("wood")); err == nil || !strings.Contains(err.Error(), "switched off") {
			t.Fatal(err)
		}
		a.expect(t, "api-1.jar.disabled | ")
	}
}

// Without the owner's word, the newest version decides.
func TestEarlierGuessDoesntStick(t *testing.T) {
	a, s := testAgent(t)
	s.sell("hud", "1", "*", "")
	s.sell("map", "1", "client", "client_only")
	for _, f := range []string{"hud", "map"} {
		if _, err := a.install(context.Background(), pid(f)); err != nil {
			t.Fatal(err)
		}
	}
	a.expect(t, "hud-1.jar | hud-1.jar:both map-1.jar:players")
	s.sell("hud", "2", "*", "client_only")
	s.sell("map", "2", "*", "client_and_server")
	for _, f := range []string{"hud", "map"} {
		if _, err := a.upload(t, f+"-2.jar", jarOf(f, "2", "*"), f+"-1.jar", false); err != nil {
			t.Fatal(err)
		}
	}
	a.expect(t, "map-2.jar | hud-2.jar:players map-2.jar:both")
}

func TestTakeOverAgain(t *testing.T) {
	ctx := context.Background()
	a, s := testAgent(t)
	s.sell("map", "1", "client", "client_only")
	s.sell("zoom", "1", "client", "client_only")
	s.sell("wood", "1", "*", "client_and_server")
	from := packFolder(t, `{"id":"my-server"}`, s.entry("map", forPlayers), s.entry("zoom", forPlayers), s.entry("wood", forBoth))
	said, err := a.takeOver(ctx, from, true)
	if err != nil || !strings.HasSuffix(said, "Mods page: wood-1.jar") {
		t.Fatal(said, err)
	}
	s.sell("map", "2", "client", "client_only")
	if _, err := a.update(ctx, []string{"map-1.jar"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.writePack(ctx, change{drop: "zoom-1.jar"}); err != nil {
		t.Fatal(err)
	}
	a.expect(t, " | map-2.jar:players")
	// The owner asks for the same list again, and newer versions stay.
	if _, err := a.takeOver(ctx, from, false); err != nil {
		t.Fatal(err)
	}
	a.expect(t, " | map-2.jar:players zoom-1.jar:players")
	// After a new Minecraft, an update of the helper has nothing to complain about.
	a.setVersions("26.5")
	if _, err := a.takeOver(ctx, from, true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.takeOver(ctx, from, false); err == nil {
		t.Fatal("a list for another Minecraft was taken over")
	}
	os.WriteFile(a.settingsPath(), []byte("null"), 0o644)
	if err := a.setPackServer(packServer{"x", "play.example.com"}); err != nil {
		t.Fatal(err)
	}
}
