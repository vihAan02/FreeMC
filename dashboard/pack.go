package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// The installer that players run is built from one list, in Modrinth's own
// modpack format. This file keeps that list true to the mods folder.
//
// The list holds two kinds of mod: the ones in the folder, which are read
// from it every time, and the ones only players run, such as a minimap,
// which live in the list alone.

type packIndex struct {
	FormatVersion int               `json:"formatVersion"`
	Game          string            `json:"game"`
	VersionID     string            `json:"versionId"`
	Name          string            `json:"name"`
	Dependencies  map[string]string `json:"dependencies"`
	Files         []packFile        `json:"files"`
}

type packFile struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Env       map[string]string `json:"env"`
	Downloads []string          `json:"downloads"`
	FileSize  int64             `json:"fileSize"`
}

// mrVersion is the part of a Modrinth version that matters here.
type mrVersion struct {
	ID            string   `json:"id"`
	ProjectID     string   `json:"project_id"`
	Name          string   `json:"name"`
	VersionNumber string   `json:"version_number"`
	VersionType   string   `json:"version_type"`
	GameVersions  []string `json:"game_versions"`
	Loaders       []string `json:"loaders"`
	Environment   string   `json:"environment"`
	Files         []mrFile `json:"files"`
	Dependencies  []struct {
		ProjectID string `json:"project_id"`
		VersionID string `json:"version_id"`
		Type      string `json:"dependency_type"`
	} `json:"dependencies"`
}

type mrFile struct {
	Hashes   map[string]string `json:"hashes"`
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Size     int64             `json:"size"`
}

func (v mrVersion) file() (mrFile, error) {
	var f mrFile
	for i, x := range v.Files {
		if x.Primary || i == 0 {
			f = x
		}
		if x.Primary {
			break
		}
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme+"://"+u.Host != modrinthCDN || checkModFile(f.Filename) != nil || len(f.Hashes["sha512"]) != 128 {
		return f, errors.New("Modrinth's answer for this mod can't be used")
	}
	return f, nil
}

// project is the mod on Modrinth that an entry of the list belongs to.
func (f packFile) project() string {
	if len(f.Downloads) > 0 {
		if m := reModAddress.FindStringSubmatch(f.Downloads[0]); m != nil {
			return m[1]
		}
	}
	return ""
}

var reModAddress = regexp.MustCompile(`^https://cdn\.modrinth\.com/data/([A-Za-z0-9]{8})/[!-~]+$`)

// Jars are only ever downloaded from Modrinth's own file server.
const (
	modrinthAPI = "https://api.modrinth.com/v2"
	modrinthCDN = "https://cdn.modrinth.com"
)

var modrinthHTTP = &http.Client{Timeout: 30 * time.Second}

func (a *Agent) modrinth(ctx context.Context, method, p string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, modrinthAPI+p, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "mcdash/"+version+" (Minecraft server dashboard)")
	req.Header.Set("Content-Type", "application/json")
	res, err := modrinthHTTP.Do(req)
	if err != nil {
		return errors.New("Modrinth can't be reached right now")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return errors.New("Modrinth doesn't know that mod")
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Modrinth answered with an error (%d)", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}

func fileHash(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// versionsOf asks Modrinth which versions these jars are, by their checksums.
func (a *Agent) versionsOf(ctx context.Context, hashes ...string) (map[string]mrVersion, error) {
	var got map[string]mrVersion
	if err := a.modrinth(ctx, "POST", "/version_files", map[string]any{"hashes": hashes, "algorithm": "sha512"}, &got); err != nil {
		return nil, err
	}
	for h, v := range got {
		// A version can hold several jars. Only the one that was asked about counts.
		v.Files = slices.DeleteFunc(v.Files, func(f mrFile) bool { return f.Hashes["sha512"] != h })
		got[h] = v
	}
	return got, nil
}

// identify asks Modrinth which of the jars in the folder it knows. Answers
// are kept, since a file's hash can only ever mean one version.
func (a *Agent) identify(ctx context.Context, mods []Mod) (map[string]mrVersion, error) {
	a.packMu.Lock()
	defer a.packMu.Unlock()
	if a.known == nil {
		a.known, a.hashes = map[string]mrVersion{}, map[string]string{}
	}
	var ask []string
	byFile := map[string]string{}
	for _, m := range mods {
		if m.Problem != "" {
			continue
		}
		key := fmt.Sprintf("%s|%d|%d", m.File, m.Size, m.modified.UnixNano())
		h := a.hashes[key]
		if h == "" {
			var err error
			if h, err = fileHash(filepath.Join(a.mods.dir, m.disk())); err != nil {
				continue
			}
			a.hashes[key] = h
		}
		byFile[m.File] = h
		if _, ok := a.known[h]; !ok {
			ask = append(ask, h)
		}
	}
	var err error
	if len(ask) > 0 {
		var got map[string]mrVersion
		if got, err = a.versionsOf(ctx, ask...); err == nil {
			maps.Copy(a.known, got)
		}
	}
	out := map[string]mrVersion{}
	for f, h := range byFile {
		if v, ok := a.known[h]; ok {
			out[f] = v
		}
	}
	return out, err
}

func (a *Agent) packPath() string { return filepath.Join(a.cfg.PackDir, "modrinth.index.json") }

func (a *Agent) readPack() (packIndex, error) {
	p := packIndex{FormatVersion: 1, Game: "minecraft", VersionID: "auto", Name: "My Server", Dependencies: map[string]string{}, Files: []packFile{}}
	return p, readJSON(a.packPath(), &p)
}

// readJSON leaves v as it is when there's no such file.
func readJSON(file string, v any) error {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil && json.Unmarshal(b, v) != nil {
		err = fmt.Errorf("%s in the pack folder is damaged, so nothing was changed", filepath.Base(file))
	}
	return err
}

func writeJSONFile(file string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".new"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	// The builder is a user of its own and has to read what's in this folder.
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// playersOnly are the entries that exist in the list and not in the folder.
func (p packIndex) playersOnly() []packFile {
	out := []packFile{}
	for _, f := range p.Files {
		if f.Env["server"] == "unsupported" {
			out = append(out, f)
		}
	}
	return out
}

// PackState is what the Mods page shows about the installer.
type PackState struct {
	Extras    []PackMod `json:"extras"`  // mods only players run
	Missing   []string  `json:"missing"` // jars Modrinth doesn't know, so the installer can't fetch them
	Minecraft string    `json:"minecraft"`
	Loader    string    `json:"loader"`
	Count     int       `json:"count"`
	Files     []LogFile `json:"files"` // finished installers, newest first
	Written   time.Time `json:"written"`
	Error     string    `json:"error"` // why the last build failed
	Latest    struct {
		Version string    `json:"version"`
		BuiltAt time.Time `json:"builtAt"`
		Windows struct {
			File string `json:"file"`
		} `json:"windows"`
		Mac struct {
			File string `json:"file"`
		} `json:"mac"`
	} `json:"latest"`
}

type PackMod struct {
	File string `json:"file"`
	Size int64  `json:"size"`
	Name string `json:"name"`
}

func (a *Agent) packState() PackState {
	p, _ := a.readPack()
	s := PackState{Extras: []PackMod{}, Missing: []string{}, Minecraft: p.Dependencies["minecraft"], Loader: p.Dependencies["fabric-loader"], Files: []LogFile{}}
	for _, f := range p.Files {
		if f.Env["client"] != "unsupported" {
			s.Count++
		}
	}
	extras := p.playersOnly()
	ids := []string{}
	for _, f := range extras {
		ids = append(ids, f.project())
	}
	names := a.titles(ids...)
	for _, f := range extras {
		file := path.Base(f.Path)
		s.Extras = append(s.Extras, PackMod{file, f.FileSize, cmp.Or(names[f.project()], strings.TrimSuffix(file, ".jar"))})
	}
	a.mu.Lock()
	s.Missing = append(s.Missing, a.missing...)
	a.mu.Unlock()
	if fi, err := os.Stat(a.packPath()); err == nil {
		s.Written = fi.ModTime()
	}
	if b, err := os.ReadFile(filepath.Join(a.cfg.OutDir, "latest.json")); err == nil {
		json.Unmarshal(b, &s.Latest)
	}
	if v, at := a.release.known(); v != "" {
		s.Latest.Version, s.Latest.BuiltAt = v, at
	}
	// systemd starts this file afresh for every build.
	if b, err := os.ReadFile(a.cfg.BuildLog); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if m, ok := strings.CutPrefix(l, "Build failed: "); ok {
				s.Error = m
			}
		}
	}
	entries, _ := os.ReadDir(a.cfg.OutDir)
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && (strings.HasSuffix(n, ".exe") || strings.HasSuffix(n, ".dmg")) {
			s.Files = append(s.Files, LogFile{e.Name(), "", fi.Size(), fi.ModTime()})
		}
	}
	sort.Slice(s.Files, func(i, j int) bool { return s.Files[i].Time.After(s.Files[j].Time) })
	return s
}

func entry(f mrFile, e map[string]string) packFile {
	h := map[string]string{"sha512": f.Hashes["sha512"]}
	if f.Hashes["sha1"] != "" {
		h["sha1"] = f.Hashes["sha1"]
	}
	return packFile{Path: "mods/" + f.Filename, Hashes: h, Env: e, Downloads: []string{f.URL}, FileSize: f.Size}
}

// versions come from the server's own log, or before its first start from
// what the setup script installed.
func (a *Agent) versions() (mc, loader string) {
	s := a.tail.summary()
	mc, loader = s.Minecraft, s.Loader
	if mc != "" && loader != "" {
		return
	}
	b, _ := os.ReadFile(a.cfg.Versions)
	for _, l := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(l, "=")
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if !reGameVersion.MatchString(v) {
			continue
		}
		if k == "MC_VERSION" && mc == "" {
			mc = v
		} else if k == "LOADER_VERSION" && loader == "" {
			loader = v
		}
	}
	return
}

var reGameVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,40}$`)

// ---- finding, adding and updating mods ----

type SearchHit struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Downloads   int64  `json:"downloads"`
	Environment string `json:"environment"`
}

func (a *Agent) searchMods(ctx context.Context, q string) ([]SearchHit, error) {
	mc, _ := a.versions()
	if mc == "" {
		p, _ := a.readPack()
		mc = p.Dependencies["minecraft"]
	}
	facets := [][]string{{"project_type:mod"}, {"categories:fabric"}}
	if mc != "" {
		facets = append(facets, []string{"versions:" + mc})
	}
	fb, _ := json.Marshal(facets)
	var got struct {
		Hits []struct {
			ProjectID   string          `json:"project_id"`
			Title       string          `json:"title"`
			Description string          `json:"description"`
			Author      string          `json:"author"`
			Downloads   int64           `json:"downloads"`
			Environment json.RawMessage `json:"environment"`
		} `json:"hits"`
	}
	if err := a.modrinth(ctx, "GET", "/search?limit=12&query="+url.QueryEscape(q)+"&facets="+url.QueryEscape(string(fb)), nil, &got); err != nil {
		return nil, err
	}
	out := []SearchHit{}
	for _, h := range got.Hits {
		out = append(out, SearchHit{h.ProjectID, cleanLine(h.Title), cleanLine(h.Description), cleanLine(h.Author), h.Downloads, strings.Trim(string(h.Environment), `"[]`)})
	}
	return out, nil
}

var reID = regexp.MustCompile(`^[A-Za-z0-9]{8}$`)

// best picks the version to install: one exact version, or the newest that
// fits this server.
func (a *Agent) best(ctx context.Context, project, versionID string) (mrVersion, error) {
	if !reID.MatchString(project + versionID) {
		return mrVersion{}, errors.New("that isn't a mod on Modrinth")
	}
	if versionID != "" {
		var v mrVersion
		return v, a.modrinth(ctx, "GET", "/version/"+versionID, nil, &v)
	}
	mc, _ := a.versions()
	if mc == "" {
		return mrVersion{}, errors.New("the server's Minecraft version isn't known yet")
	}
	g, _ := json.Marshal([]string{mc})
	var list []mrVersion
	if err := a.modrinth(ctx, "GET", "/project/"+project+"/version?loaders="+url.QueryEscape(`["fabric"]`)+"&game_versions="+url.QueryEscape(string(g)), nil, &list); err != nil {
		return mrVersion{}, err
	}
	// The list is newest first. A finished release beats a newer beta.
	for _, v := range list {
		if v.VersionType == "release" {
			return v, nil
		}
	}
	if len(list) > 0 {
		return list[0], nil
	}
	return mrVersion{}, fmt.Errorf("there's no version of it for Minecraft %s with Fabric yet", mc)
}

// fetch downloads one jar and only accepts it if its hash is the one
// Modrinth lists.
func (a *Agent) fetch(ctx context.Context, f mrFile) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "mcdash/"+version+" (Minecraft server dashboard)")
	res, err := (&http.Client{Transport: modrinthHTTP.Transport, Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return "", errors.New("the download from Modrinth didn't work")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the download from Modrinth didn't work (%d)", res.StatusCode)
	}
	tmp, err := os.CreateTemp(a.cfg.WorkDir, "upload-*")
	if err != nil {
		return "", err
	}
	h := sha512.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(res.Body, maxModSize+1))
	if err2 := tmp.Close(); err == nil {
		err = err2
	}
	if err == nil && (n > maxModSize || hex.EncodeToString(h.Sum(nil)) != f.Hashes["sha512"]) {
		err = errors.New("the download doesn't match what Modrinth lists, so it was thrown away")
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// Update is a newer version of a mod that's in the folder or the list.
type Update struct {
	File string `json:"file"`
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
	next mrVersion
	env  map[string]string // what the list says, for a mod that only players run
}

func (a *Agent) updates(ctx context.Context) ([]Update, error) {
	mc, _ := a.versions()
	if mc == "" {
		return nil, errors.New("the server's Minecraft version isn't known yet")
	}
	s, err := a.stock(ctx)
	if err != nil {
		return nil, err
	}
	type spot struct {
		file, name, from string
		env              map[string]string
	}
	where := map[string]spot{}
	var hashes []string
	for _, m := range s.mods {
		if v, ok := s.known[m.File]; ok {
			if f, err := v.file(); err == nil {
				where[f.Hashes["sha512"]] = spot{m.File, m.Name, m.Version, nil}
				hashes = append(hashes, f.Hashes["sha512"])
			}
		}
	}
	for _, x := range s.list.playersOnly() {
		where[x.Hashes["sha512"]] = spot{path.Base(x.Path), strings.TrimSuffix(path.Base(x.Path), ".jar"), "", x.Env}
		hashes = append(hashes, x.Hashes["sha512"])
	}
	out := []Update{}
	if len(hashes) == 0 {
		return out, nil
	}
	var got map[string]mrVersion
	if err := a.modrinth(ctx, "POST", "/version_files/update", map[string]any{
		"hashes": hashes, "algorithm": "sha512", "loaders": []string{"fabric"}, "game_versions": []string{mc},
	}, &got); err != nil {
		return nil, err
	}
	for h, v := range got {
		w, ok := where[h]
		f, err := v.file()
		if !ok || err != nil || f.Hashes["sha512"] == h {
			continue
		}
		out = append(out, Update{w.file, w.name, w.from, cleanLine(v.VersionNumber), v, w.env})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// update swaps mods for newer versions, all of them or none. Where a mod goes
// doesn't change with its version.
func (a *Agent) update(ctx context.Context, files []string) ([]string, error) {
	all, err := a.updates(ctx)
	if err != nil {
		return nil, err
	}
	done := []string{}
	var c change
	defer func() {
		for _, j := range c.jars {
			os.Remove(j.tmp)
		}
	}()
	for _, u := range all {
		if !slices.Contains(files, u.File) {
			continue
		}
		f, err := u.next.file()
		if err != nil {
			return nil, err
		}
		if u.env != nil {
			c.list = append(c.list, entry(f, u.env))
		} else {
			tmp, err := a.fetch(ctx, f)
			if err != nil {
				return nil, err
			}
			m := readMod(tmp)
			m.File, m.Enabled = f.Filename, true
			c.jars = append(c.jars, jar{tmp, u.File, m, u.next})
			if m.Problem != "" {
				return nil, errors.New(m.Problem)
			}
		}
		done = append(done, u.Name)
	}
	if len(done) == 0 {
		return done, nil
	}
	if _, _, err := a.writePack(ctx, c); err != nil {
		return nil, err
	}
	return done, nil
}

// watchMods notices every change to the folder, whoever made it, whether by
// this page, a file app or a restored backup, and rewrites the list. The web
// process sees the new list and starts the build.
func (a *Agent) watchMods() {
	last, since := "", time.Now()
	for ; ; time.Sleep(5 * time.Second) {
		mc, loader := a.versions()
		now := a.mods.fingerprint() + "|" + mc + "|" + loader
		if now != last {
			last, since = now, time.Now()
			continue
		}
		if since.IsZero() || time.Since(since) < 10*time.Second || mc == "" {
			continue // settled and written, or still changing
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		_, changed, err := a.writePack(ctx, change{})
		cancel()
		if err != nil {
			since = time.Now().Add(50 * time.Second) // try again in a minute
			continue
		}
		since = time.Time{}
		if changed {
			log.Print("the installer's mod list changed")
		}
	}
}
