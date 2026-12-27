package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxModSize = 512 << 20
	offSuffix  = ".disabled"
)

// Mod is one jar in the mods folder.
type Mod struct {
	File        string `json:"file"` // without .disabled
	Enabled     bool   `json:"enabled"`
	Size        int64  `json:"size"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Side        string `json:"side"` // both, server, client or unknown
	Problem     string `json:"problem,omitempty"`
	modified    time.Time
}

var reModFile = regexp.MustCompile(`^[A-Za-z0-9\[(][A-Za-z0-9 ._+,'!&~()\[\]-]{0,180}\.jar$`)

func checkModFile(name string) error {
	if !reModFile.MatchString(name) {
		return errors.New("that file name can't be used here; it has to end in .jar and use plain letters, numbers and dashes")
	}
	return nil
}

type modStore struct {
	dir   string
	mu    sync.Mutex
	cache map[string]Mod
}

func newModStore(dir string) *modStore { return &modStore{dir: dir, cache: map[string]Mod{}} }

func (s *modStore) list() ([]Mod, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Mod{}, nil
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh := map[string]Mod{}
	out := []Mod{}
	for _, e := range entries {
		disk := e.Name()
		file := strings.TrimSuffix(disk, offSuffix)
		if checkModFile(file) != nil {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		key := fmt.Sprintf("%s|%d|%d", file, fi.Size(), fi.ModTime().UnixNano())
		m, ok := s.cache[key]
		if !ok {
			m = readMod(filepath.Join(s.dir, disk))
			m.File, m.Size, m.modified = file, fi.Size(), fi.ModTime()
			if m.Name == "" {
				m.Name = strings.TrimSuffix(file, ".jar")
			}
		}
		fresh[key] = m
		m.Enabled = file == disk
		out = append(out, m)
	}
	s.cache = fresh
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].File < out[j].File
	})
	return out, nil
}

// fingerprint changes whenever the set of mods the server would load does.
func (s *modStore) fingerprint() string {
	mods, err := s.list()
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, m := range mods {
		if m.Enabled {
			fmt.Fprintf(&b, "%s|%d|%d\n", m.File, m.Size, m.modified.UnixNano())
		}
	}
	return b.String()
}

// readMod looks inside a jar. The jar can say anything, so sizes are capped
// and the page only ever shows these fields as text.
func readMod(path string) Mod {
	m := Mod{Side: "unknown"}
	z, err := zip.OpenReader(path)
	if err != nil {
		m.Problem = "This file is damaged or isn't a jar."
		return m
	}
	defer z.Close()
	var meta *zip.File
	other := ""
	for _, f := range z.File {
		switch f.Name {
		case "fabric.mod.json":
			meta = f
		case "META-INF/mods.toml", "mcmod.info":
			other = "Forge"
		case "META-INF/neoforge.mods.toml":
			other = "NeoForge"
		case "plugin.yml", "paper-plugin.yml":
			if other == "" {
				other = "Bukkit or Paper"
			}
		}
	}
	if meta == nil {
		if other != "" {
			m.Problem = "This is made for " + other + ", not Fabric."
		} else {
			m.Problem = "This isn't a Fabric mod."
		}
		return m
	}
	r, err := meta.Open()
	if err != nil {
		m.Problem = "This file is damaged."
		return m
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		m.Problem = "This file is damaged."
		return m
	}
	var j struct {
		ID          string          `json:"id"`
		Name        string          `json:"name"`
		Version     string          `json:"version"`
		Description string          `json:"description"`
		Environment json.RawMessage `json:"environment"`
	}
	if json.Unmarshal(raw, &j) != nil && json.Unmarshal(relaxJSON(raw), &j) != nil {
		m.Problem = "This mod's details can't be read."
		return m
	}
	clip := func(s string, n int) string {
		r := []rune(cleanLine(strings.Join(strings.Fields(s), " ")))
		if len(r) > n {
			return string(r[:n]) + "…"
		}
		return string(r)
	}
	m.ID, m.Name, m.Version = clip(j.ID, 64), clip(j.Name, 80), clip(j.Version, 60)
	m.Description = clip(j.Description, 240)
	if m.Name == "" {
		m.Name = m.ID
	}
	switch strings.Trim(string(j.Environment), `"`) {
	case "client":
		m.Side = "client"
	case "server":
		m.Side = "server"
	default:
		m.Side = "both"
	}
	return m
}

// relaxJSON escapes raw line breaks inside strings, which some mods ship and
// Fabric accepts.
func relaxJSON(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	out := make([]byte, 0, len(b)+64)
	in, esc := false, false
	for _, c := range b {
		if in && c < 0x20 {
			out = append(out, fmt.Sprintf(`\u%04x`, c)...)
			esc = false
			continue
		}
		if in && esc {
			esc = false
		} else if in && c == '\\' {
			esc = true
		} else if c == '"' {
			in = !in
		}
		out = append(out, c)
	}
	return out
}

// jar is a checked file on its way into the folder, where it may replace old.
type jar struct {
	tmp, old string
	m        Mod
	v        mrVersion // empty when Modrinth doesn't know it
}

// swap moves jars in and others out. Until done is called, undo puts all of
// it back. What goes out waits in a folder of its own on the same disk.
func (s *modStore) swap(in []jar, out []Mod, work string) (done, undo func(), err error) {
	var moves [][2]string
	aside := ""
	undo = func() {
		for i := len(moves) - 1; i >= 0; i-- {
			os.Rename(moves[i][1], moves[i][0])
		}
		os.Remove(aside) // only if it's empty again
	}
	move := func(from, to string) {
		if err == nil {
			if err = os.Rename(from, to); err == nil {
				moves = append(moves, [2]string{from, to})
			}
		}
	}
	if len(in) > 0 {
		err = os.MkdirAll(s.dir, 0o755)
	}
	if err == nil && len(out) > 0 {
		aside, err = os.MkdirTemp(work, "upload-old-")
	}
	// An old file only goes first when the new one has the same name.
	for _, last := range []bool{false, true} {
		for _, m := range out {
			if last != slices.ContainsFunc(in, func(j jar) bool { return j.m.disk() == m.disk() }) {
				move(filepath.Join(s.dir, m.disk()), filepath.Join(aside, m.disk()))
			}
		}
		for _, j := range in {
			if !last && err == nil {
				if err = os.Chmod(j.tmp, 0o644); err == nil {
					move(j.tmp, filepath.Join(s.dir, j.m.disk()))
				}
			}
		}
	}
	if err != nil {
		undo()
	}
	return func() { os.RemoveAll(aside) }, undo, err
}

func (m Mod) disk() string {
	if m.Enabled {
		return m.File
	}
	return m.File + offSuffix
}

func (s *modStore) find(file string) (Mod, error) {
	mods, err := s.list()
	if err != nil {
		return Mod{}, err
	}
	for _, m := range mods {
		if m.File == file {
			return m, nil
		}
	}
	return Mod{}, errors.New("that mod isn't in the folder any more")
}

func (s *modStore) enable(file string, on bool) error {
	m, err := s.find(file)
	if err != nil || m.Enabled == on {
		return err
	}
	from := filepath.Join(s.dir, m.disk())
	m.Enabled = on
	return os.Rename(from, filepath.Join(s.dir, m.disk()))
}

func (s *modStore) remove(file string) error {
	m, err := s.find(file)
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(s.dir, m.disk()))
}
