package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Every mod has a place: with the players alone, on the server alone, or
// both. The first kind lives in the installer's list and never in the folder.
const (
	forPlayers = "players"
	forServer  = "server"
	forBoth    = "both"
)

// placeOf sorts a mod by what its jar says, and Modrinth's word for where it
// runs.
func placeOf(jar, modrinth string) string {
	if jar == "client" {
		return forPlayers // Fabric wouldn't load it on a server anyway
	}
	switch modrinth {
	case "client_only", "client_only_server_optional", "singleplayer_only":
		return forPlayers
	case "server_only", "dedicated_server_only", "server_only_client_optional":
		return forServer
	case "client_and_server", "client_or_server", "client_or_server_prefers_both":
		return forBoth
	}
	if jar == "server" {
		return forServer
	}
	return forBoth
}

// envOf says the same in the list's own words, and placeIn reads them.
func envOf(place string) map[string]string {
	e := map[string]string{"client": "required", "server": "required"}
	if place == forPlayers {
		e["server"] = "unsupported"
	} else if place == forServer {
		e["client"] = "unsupported"
	}
	return e
}

func placeIn(e map[string]string) string {
	if e["server"] == "unsupported" {
		return forPlayers
	} else if e["client"] == "unsupported" {
		return forServer
	}
	return forBoth
}

// ownerNote is what the list itself has no room for.
type ownerNote struct {
	// Had names every mod, by project, that was ever in the list for players
	// alone. Friends can have others that this server never heard of, and those
	// must not look as if the owner had removed them.
	Had      []string `json:"had,omitempty"`
	Imported string   `json:"imported,omitempty"` // the checksum of the list that was taken over
	// Sides is what that list said about each mod, by project. A mod that's
	// off isn't in the list, so what the list said about it waits here too.
	Sides map[string]map[string]string `json:"sides,omitempty"`
}

func (a *Agent) notePath() string { return filepath.Join(a.cfg.PackDir, "owner.json") }

// stock is what the folder and the list hold at one moment.
type stock struct {
	mods  []Mod
	known map[string]mrVersion // by file
	list  packIndex
	note  ownerNote
}

func (a *Agent) stock(ctx context.Context) (s stock, err error) {
	if s.mods, err = a.mods.list(); err != nil {
		return s, err
	}
	if s.known, err = a.identify(ctx, s.mods); err != nil {
		return s, err
	}
	if s.list, err = a.readPack(); err != nil {
		return s, err
	}
	return s, readJSON(a.notePath(), &s.note)
}

// inFolder prefers a jar that is on, since only that one does anything.
func (s stock) inFolder(project string) (found Mod, ok bool) {
	for _, m := range s.mods {
		if v, known := s.known[m.File]; known && v.ProjectID == project && (!ok || m.Enabled) {
			found, ok = m, true
		}
	}
	return found, ok
}

func (s stock) inList(project string) (packFile, bool) {
	for _, x := range s.list.playersOnly() {
		if x.project() == project {
			return x, true
		}
	}
	return packFile{}, false
}

// said is what the owner's list says about a mod, or nil.
func (s stock) said(project string) map[string]string {
	noted := s.note.Sides[project]
	for _, x := range s.list.Files {
		// The note knows better about a mod that only players have for now.
		if x.project() == project && x.Env != nil && (noted == nil || placeIn(x.Env) != forPlayers) {
			return x.Env
		}
	}
	return noted
}

// word is the place that the owner's list gives a mod, or empty. "optional"
// alone isn't the owner's word: the helper writes it when a mod for players
// was put in the folder by hand, and that can still be sorted.
func (s stock) word(project string) string {
	e := s.said(project)
	if project == "" || e == nil || e["server"] == "optional" && s.note.Sides[project] == nil {
		return ""
	}
	return placeIn(e)
}

// change is what one request wants done to the folder and the list.
type change struct {
	jars  []jar
	out   string     // a jar that leaves the folder
	list  []packFile // for the players alone
	drop  string     // a file that leaves the list
	sides map[string]map[string]string
	// These two are for a list that is taken over.
	imported, name string
}

// plan works out the new list, and which jars have to go, without changing
// anything yet.
func (a *Agent) plan(s stock, c change) (next stock, out []Mod, missing []string, err error) {
	next = stock{known: maps.Clone(s.known), list: s.list, note: s.note}
	next.note.Sides = map[string]map[string]string{}
	maps.Copy(next.note.Sides, s.note.Sides)
	for _, m := range s.mods {
		goes := m.File == c.out && c.out != ""
		for _, j := range c.jars {
			if m.File == j.old {
				goes = true
			} else if strings.EqualFold(m.File, j.m.File) {
				return next, nil, nil, fmt.Errorf("there's already another mod in the folder with the name %s", m.File)
			}
		}
		if goes {
			out = append(out, m)
			delete(next.known, m.File)
		} else {
			next.mods = append(next.mods, m)
		}
	}
	for i := range c.jars {
		j := &c.jars[i]
		for _, m := range out {
			if m.File == j.old {
				j.m.Enabled = m.Enabled // a mod that was off stays off
			}
		}
		next.mods = append(next.mods, j.m)
		if j.v.ID != "" {
			next.known[j.m.File] = j.v
		}
	}

	files, missing := []packFile{}, []string{}
	taken := map[string]bool{} // projects and names that have their place
	for _, m := range next.mods {
		if m.Problem != "" {
			continue
		}
		v, ok := next.known[m.File]
		if m.Enabled { // one that's off does nothing for friends
			taken[strings.ToLower(m.File)] = true
			if ok {
				taken[v.ProjectID] = true
			}
		}
		f, err := v.file()
		if !ok || err != nil {
			if m.Enabled && m.Side != "server" {
				missing = append(missing, m.File)
			}
			continue
		}
		rule, e, noted := placeOf(m.Side, v.Environment), c.sides[v.ProjectID], false
		if e == nil {
			e, noted = s.said(v.ProjectID), true
		}
		if e == nil {
			e, noted = envOf(rule), false
		}
		if e["server"] == "unsupported" {
			// It is on the server, whatever the list or its author meant.
			e = map[string]string{"client": e["client"], "server": "required"}
			if rule == forPlayers {
				e["server"] = "optional"
			}
		}
		if m.Enabled {
			files = append(files, entry(f, e))
			taken[strings.ToLower(f.Filename)] = true
		} else if noted && e["server"] != "optional" {
			next.note.Sides[v.ProjectID] = e
		}
	}
	add := func(x packFile) {
		id, name := x.project(), strings.ToLower(path.Base(x.Path))
		if !taken[name] && (id == "" || !taken[id]) {
			taken[id], taken[name] = true, true
			files = append(files, x)
		}
	}
	old := s.list.playersOnly()
	keep := func() {
		for _, x := range old {
			// An imported list can say that friends don't need one of these.
			if path.Base(x.Path) != c.drop && placeIn(c.sides[x.project()]) != forServer {
				add(x)
			}
		}
	}
	if c.imported != "" {
		keep() // what is here may have been updated since that list was made
	}
	for _, x := range c.list {
		add(x)
	}
	keep()
	// A mod that friends had by itself was in the folder too, and its jar is
	// gone or off now. That is about the server, so friends keep it.
	for _, x := range s.list.Files {
		id := x.project()
		if placeIn(x.Env) == forBoth && c.sides[id] == nil && slices.Contains(s.note.Had, id) && !taken[id] {
			x.Env = envOf(forPlayers)
			add(x)
			if next.note.Sides[id] != nil {
				next.note.Sides[id] = x.Env
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })

	next.list.Files, next.list.FormatVersion, next.list.Game = files, 1, "minecraft"
	next.list.Dependencies = map[string]string{}
	mc, loader := a.versions()
	for k, v := range map[string]string{"minecraft": mc, "fabric-loader": loader} {
		if v == "" {
			v = s.list.Dependencies[k]
		}
		if v == "" {
			return next, nil, nil, errors.New("the server's Minecraft and Fabric versions aren't known yet")
		}
		next.list.Dependencies[k] = v
	}
	for id, e := range c.sides {
		if c.imported != "" || next.note.Sides[id] != nil {
			next.note.Sides[id] = e
		}
	}
	if c.imported != "" {
		next.list.Name, next.note.Imported = c.name, c.imported
	}
	next.note.Had = slices.Clone(s.note.Had)
	for _, x := range append(old, next.list.playersOnly()...) {
		if id := x.project(); id != "" && !slices.Contains(next.note.Had, id) {
			next.note.Had = append(next.note.Had, id)
		}
	}
	slices.Sort(next.note.Had)
	return next, out, missing, nil
}

// writePack brings the list in line with the mods folder, along with a change
// to either of them, and says whether the list is another one now. It asks
// Modrinth before anything moves, and refuses to write a list it can't stand
// behind: a missing mod would quietly drop out of the installer. When a step
// fails, the ones before it are taken back.
func (a *Agent) writePack(ctx context.Context, c change) (stock, bool, error) {
	a.listMu.Lock()
	defer a.listMu.Unlock()
	s, err := a.stock(ctx)
	if err != nil {
		return s, false, err
	}
	next, out, missing, err := a.plan(s, c)
	if err != nil {
		return s, false, err
	}
	done, undo, err := a.mods.swap(c.jars, out, a.cfg.WorkDir)
	if err != nil {
		return s, false, err
	}
	differ := func(x, y any) bool {
		was, _ := json.Marshal(x)
		now, _ := json.Marshal(y)
		return !bytes.Equal(was, now)
	}
	changed, noted := differ(s.list, next.list), differ(s.note, next.note)
	if noted {
		err = writeJSONFile(a.notePath(), next.note)
	}
	if err == nil && changed {
		if err = writeJSONFile(a.packPath(), next.list); err != nil && noted {
			writeJSONFile(a.notePath(), s.note)
		}
	}
	if err != nil {
		undo()
		return s, false, err
	}
	done()
	a.mu.Lock()
	a.missing = missing
	a.mu.Unlock()
	return next, changed, nil
}

// item is a mod that a request adds, or one that such a mod needs.
type item struct {
	v          mrVersion // empty when Modrinth doesn't know the jar
	f          mrFile
	m          Mod
	tmp, old   string // the jar, and the one in the folder that it replaces
	now, place string // where it is already, and where it belongs
	// A mod on the server, or one that friends have, can't run without it.
	server, players bool
}

// place is the owner's word, if there is one. The helper's own guess about an
// earlier version isn't. Only a mod that is needed on the other side too, and
// can run there, ends up on both.
func (s stock) place(i *item) string {
	p, w := placeOf(i.m.Side, i.v.Environment), i.now
	if w == "" && i.m.Side == "client" {
		return p // the server couldn't load it, wherever the last version was
	}
	if w == "" {
		if e := s.note.Sides[i.v.ProjectID]; e != nil {
			w = placeIn(e)
		}
	}
	if w == "" {
		return p
	}
	if w == forPlayers && i.server && p != forPlayers || w == forServer && i.players && p != forServer {
		return forBoth
	}
	return w
}

// bring adds a mod along with the mods it can't run without, each to its own
// place, and names those. Everything is downloaded and checked first.
func (a *Agent) bring(ctx context.Context, s stock, first *item) ([]string, error) {
	type need struct {
		project, version string
		server, players  bool
	}
	var queue []need
	all, by := []*item{first}, map[string]*item{first.v.ProjectID: first}
	defer func() {
		for _, i := range all {
			os.Remove(i.tmp)
		}
	}()
	settle := func(i *item) (err error) {
		was := i.place
		i.place = s.place(i)
		if i.place != forPlayers && i.tmp == "" && (i.now == "" || i.now == forPlayers) {
			if i.tmp, err = a.fetch(ctx, i.f); err != nil {
				return err
			}
			if i.m = readMod(i.tmp); i.m.Problem != "" {
				return errors.New(i.m.Problem)
			}
			i.m.File = i.f.Filename
			if n := slices.IndexFunc(s.mods, func(m Mod) bool { return m.ID != "" && m.ID == i.m.ID }); n >= 0 {
				if !s.mods[n].Enabled {
					return errOff
				}
				// A build of it that Modrinth doesn't know does the job too.
				i.now, i.place = forBoth, forBoth
				return nil
			}
			i.place = s.place(i)
		}
		if i.place == was {
			return nil
		}
		for _, d := range i.v.Dependencies {
			if d.Type == "required" && d.ProjectID+d.VersionID != "" {
				queue = append(queue, need{d.ProjectID, d.VersionID, i.place != forPlayers, i.place != forServer})
			}
		}
		return nil
	}
	find := func(n need) (*item, error) {
		i, err := &item{}, error(nil)
		if n.project == "" {
			if i.v, err = a.best(ctx, "", n.version); err != nil {
				return nil, err
			}
			n.project = i.v.ProjectID
		}
		if i := by[n.project]; i != nil {
			return i, nil
		}
		x, listed := s.inList(n.project)
		if m, ok := s.inFolder(n.project); ok && (m.Enabled || !listed) {
			if !m.Enabled {
				return nil, errOff
			}
			i.v, i.m, i.now = s.known[m.File], m, forBoth
			if s.word(n.project) == forServer {
				i.now = forServer
			}
		} else {
			if listed {
				got, err := a.versionsOf(ctx, x.Hashes["sha512"])
				if err != nil {
					return nil, err
				}
				i.v, i.now = got[x.Hashes["sha512"]], forPlayers
			}
			if i.v.ID == "" {
				if i.v, err = a.best(ctx, n.project, ""); err != nil {
					return nil, err
				}
			}
			if i.f, err = i.v.file(); err != nil {
				return nil, err
			}
		}
		i.place = i.now
		all, by[n.project] = append(all, i), i
		return i, nil
	}

	if err := settle(first); err != nil {
		return nil, err
	}
	for ; len(queue) > 0; queue = queue[1:] {
		if len(all) > 50 {
			return nil, errors.New("that mod needs too many others; add them one at a time")
		}
		n := queue[0]
		if _, ok := s.inList(n.project); ok && !n.server {
			continue
		}
		i, err := find(n)
		if err == nil {
			i.server, i.players = i.server || n.server, i.players || n.players
			err = settle(i)
		}
		if err != nil {
			name := a.titles(n.project)[n.project]
			if name == "" {
				name = "another mod"
			}
			return nil, fmt.Errorf("it needs %s, which can't be added: %w", name, err)
		}
	}

	c, also := change{sides: map[string]map[string]string{}}, []string{}
	for _, i := range all {
		if i.place == i.now {
			continue
		}
		id := i.v.ProjectID
		e := s.said(id)
		if s.word(id) != i.place {
			e = envOf(i.place)
		}
		if id != "" {
			c.sides[id] = e
		}
		if i.now == forServer {
			continue // it stays where it is, and friends get it from now on
		}
		if i != first {
			i.m.File = i.f.Filename
			also = append(also, i.m.File)
		}
		if i.place == forPlayers {
			c.list = append(c.list, entry(i.f, e))
			if i.old != "" {
				c.out = i.old
			}
		} else {
			i.m.Enabled = true
			c.jars = append(c.jars, jar{i.tmp, i.old, i.m, i.v})
		}
	}
	_, _, err := a.writePack(ctx, c)
	return also, err
}

// install adds a mod from Modrinth.
func (a *Agent) install(ctx context.Context, project string) ([]string, error) {
	s, err := a.stock(ctx)
	if err != nil {
		return nil, err
	}
	i := &item{}
	if i.v, err = a.best(ctx, project, ""); err != nil {
		return nil, err
	}
	if i.f, err = i.v.file(); err != nil {
		return nil, err
	}
	_, folder := s.inFolder(i.v.ProjectID)
	_, list := s.inList(i.v.ProjectID)
	if folder || list {
		return nil, errHere
	}
	also, err := a.bring(ctx, s, i)
	if err == nil && i.now != "" {
		err = errHere
	}
	return append([]string{i.f.Filename}, also...), err
}

var (
	errHere = errors.New("that mod is already here")
	errOff  = errors.New("it's on the server but switched off, so switch it on first")
)

// add sorts a finished upload. It may ask something first, and then the
// upload has to stay for the next try.
func (a *Agent) add(ctx context.Context, tmp, name, replace string, anyway bool) (answer any, asks bool, err error) {
	if err := checkModFile(name); err != nil {
		return nil, false, err
	}
	fi, err := os.Lstat(tmp)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false, errors.New("that upload can't be found")
	}
	if fi.Size() > maxModSize {
		return nil, false, fmt.Errorf("that file is over %d MB", maxModSize>>20)
	}
	i := &item{tmp: tmp, m: readMod(tmp)}
	if i.m.Problem != "" {
		return nil, false, errors.New(i.m.Problem + " Nothing was added.")
	}
	sum, err := fileHash(tmp)
	if err != nil {
		return nil, false, err
	}
	got, err := a.versionsOf(ctx, sum)
	if err != nil {
		return nil, false, err
	}
	if f, err := got[sum].file(); err == nil {
		i.v, i.f = got[sum], f
	}
	s, err := a.stock(ctx)
	if err != nil {
		return nil, false, err
	}
	place := s.place(i)
	i.m.File, i.m.Size, i.m.Enabled = name, fi.Size(), true
	if place == forPlayers {
		if i.v.ID == "" {
			return nil, false, errors.New("Only players need this mod, and their installers download mods from Modrinth, which doesn't know this file. So they couldn't get it, and nothing was added.")
		}
		i.m.File = i.f.Filename
	}

	have, list := s.twin(i.m, i.v.ProjectID, replace)
	switch {
	case have.File == "":
	case list != nil && place == forPlayers && list.Hashes["sha512"] == sum,
		list == nil && place != forPlayers && have.Enabled && have.Size == fi.Size() && a.sameFile(have, sum):
		i.now, i.m.File = place, have.File // this very file is there already
	case list == nil:
		i.old = have.File
	}
	mc, _ := a.versions()
	if i.now == "" && !anyway && i.v.ID != "" && mc != "" && !slices.Contains(i.v.GameVersions, mc) {
		return map[string]any{"wrong": map[string]any{"name": i.m.Name, "wants": append([]string{}, i.v.GameVersions...), "server": mc}}, true, nil
	}
	if i.now == "" && have.File != "" && have.File != replace {
		if list != nil {
			id := list.project()
			have.Name = a.titles(id)[id]
			if have.Name == "" {
				have.Name = strings.TrimSuffix(have.File, ".jar")
			}
			// Without an answer, the file's name says enough.
			got, _ := a.versionsOf(ctx, list.Hashes["sha512"])
			have.Version = cleanLine(got[list.Hashes["sha512"]].VersionNumber)
		}
		return map[string]any{"have": have, "new": i.m}, true, nil
	}
	also, err := a.bring(ctx, s, i)
	if err != nil {
		return nil, false, err
	}
	return map[string]any{"place": i.place, "file": i.m.File, "name": i.m.Name, "also": also}, false, nil
}

// twin finds what an upload would replace: another version of the same mod,
// or a file with the same name. For one that only players have, it's an entry
// of the list. The one that the owner agreed to replace comes first.
func (s stock) twin(m Mod, project, replace string) (have Mod, list *packFile) {
	for _, h := range s.mods {
		v, known := s.known[h.File]
		if strings.EqualFold(h.File, m.File) || h.ID != "" && h.ID == m.ID || known && v.ProjectID == project {
			if have.File == "" || h.File == replace {
				have = h
			}
		}
	}
	for _, x := range s.list.playersOnly() {
		file := path.Base(x.Path)
		if strings.EqualFold(file, m.File) || project != "" && x.project() == project {
			if have.File == "" || file == replace && have.File != replace {
				have, list = Mod{File: file, Enabled: true, Size: x.FileSize, Side: "client"}, &x
			}
		}
	}
	return have, list
}

func (a *Agent) sameFile(m Mod, sum string) bool {
	h, err := fileHash(filepath.Join(a.mods.dir, m.disk()))
	return err == nil && h == sum
}

// titles are what people call these mods on Modrinth. A page can do without
// them, so it waits only for a moment, and a failure isn't tried again at once.
func (a *Agent) titles(projects ...string) map[string]string {
	a.mu.Lock()
	ask := []string{}
	for _, id := range projects {
		if _, ok := a.named[id]; !ok && reID.MatchString(id) {
			ask = append(ask, id)
		}
	}
	now := time.Now()
	wait := len(ask) > 0 && now.After(a.askNames)
	if wait {
		a.askNames = now.Add(time.Minute)
	}
	a.mu.Unlock()
	if wait {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ids, _ := json.Marshal(ask)
			var got []struct{ ID, Title string }
			if a.modrinth(ctx, "GET", "/projects?ids="+url.QueryEscape(string(ids)), nil, &got) != nil {
				return
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			a.askNames = time.Time{}
			if a.named == nil {
				a.named = map[string]string{}
			}
			for _, id := range ask {
				a.named[id] = ""
			}
			for _, p := range got {
				if t := []rune(cleanLine(p.Title)); len(t) > 80 {
					p.Title = string(t[:80])
				}
				a.named[p.ID] = cleanLine(p.Title)
			}
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]string{}
	for _, id := range projects {
		out[id] = a.named[id]
	}
	return out
}
