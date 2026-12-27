package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var reName = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// Agent does everything that touches the server's files or its console. It
// runs as the same user as the game, so a bad mod gains nothing from it, and
// only the web process can open its socket.
type Agent struct {
	cfg  Config
	boot string // changes when the agent restarts and line numbers start over
	tail *Tailer
	mods *modStore
	rest restorer
	busy sync.Mutex // one change to files at a time

	mu       sync.Mutex
	atStart  string // the mods the running server loaded
	opened   string // and the world it opened, if its log doesn't say
	sizes    map[string]*sizeNote
	missing  []string          // mods Modrinth doesn't know
	named    map[string]string // what mods are called, by project
	askNames time.Time         // not before this
	pinged   *Ping
	pingedAt time.Time

	noteMu  sync.Mutex // one writer of the note about the start at a time
	release release
	listMu  sync.Mutex // one writer of the installer's list at a time

	packMu sync.Mutex
	known  map[string]mrVersion // by sha512
	hashes map[string]string
}

// LogPage is one batch of console lines.
type LogPage struct {
	Boot  string `json:"boot"`
	Lines []Line `json:"lines"`
}

// AgentState is what the agent knows about the server, without systemd.
type AgentState struct {
	Name        string       `json:"name"`
	Installed   bool         `json:"installed"`
	EULA        bool         `json:"eula"`
	Minecraft   string       `json:"minecraft"`
	Loader      string       `json:"loader"`
	World       string       `json:"world"`
	Opened      string       `json:"opened"`  // the world that the last start opened
	NoWorld     bool         `json:"noWorld"` // the next start makes it
	WorldBytes  int64        `json:"worldBytes"`
	DiskTotal   int64        `json:"diskTotal"`
	DiskFree    int64        `json:"diskFree"`
	Answering   bool         `json:"answering"`
	PingMS      int64        `json:"pingMs"`
	Asked       time.Time    `json:"asked"` // when the server last answered
	Stopping    bool         `json:"stopping"`
	Players     PlayersState `json:"players"`
	LagHour     int          `json:"lagHour"`
	LastError   string       `json:"lastError"`
	ModsChanged bool         `json:"modsChanged"`
	Pending     bool         `json:"pending"` // settings wait for a restart
	Pack        time.Time    `json:"pack"`    // when the installer's list last changed
	Restore     *Restore     `json:"restore"`
	Port        int          `json:"port"`
}

type PlayersState struct {
	Count    int            `json:"count"`
	Max      int            `json:"max"`
	Online   []OnlinePlayer `json:"online"`
	Enforced bool           `json:"enforced"` // the whitelist is on
}

type OnlinePlayer struct {
	Name  string     `json:"name"`
	Since *time.Time `json:"since,omitempty"`
}

func newAgent(cfg Config) *Agent {
	return &Agent{
		cfg:  cfg,
		boot: strconv.FormatInt(time.Now().UnixNano(), 36),
		tail: newTailer(filepath.Join(cfg.ServerDir, "logs", "latest.log")),
		mods: newModStore(filepath.Join(cfg.ServerDir, "mods")),
		rest: restorer{cfg}, sizes: map[string]*sizeNote{},
	}
}

func runAgent(cfg Config) error {
	os.MkdirAll(cfg.WorkDir, 0o700)
	a := newAgent(cfg)
	for _, kind := range []string{"upload-*", "world-*"} {
		old, _ := filepath.Glob(filepath.Join(cfg.WorkDir, kind))
		for _, f := range old {
			os.RemoveAll(f)
		}
	}
	if err := a.rest.recover(); err != nil {
		log.Printf("couldn't finish an interrupted restore: %v", err)
	}
	a.tail.onNewLog = a.serverStarted
	a.tail.onJoin = a.joined
	a.tail.onGuard = a.guarded
	go a.tail.run()
	go a.watchMods()
	go a.watchReleases()

	l, err := listen("unix", cfg.AgentSock)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	log.Printf("agent ready for %s", cfg.ServerDir)
	return srv.Serve(l)
}

func (a *Agent) routes() http.Handler {
	mux := http.NewServeMux()
	get := func(path string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := f(r)
			reply(w, v, err)
		})
	}
	get("/state", func(r *http.Request) (any, error) { return a.state(), nil })
	get("/log", func(r *http.Request) (any, error) {
		after, _ := strconv.ParseInt(r.FormValue("after"), 10, 64)
		return LogPage{a.boot, a.tail.after(after, 600, 0, nil)}, nil
	})
	get("/players", func(r *http.Request) (any, error) { return a.people(), nil })
	get("/props", func(r *http.Request) (any, error) { return a.shownProps(), nil })
	get("/worlds", func(r *http.Request) (any, error) { return a.worlds() })
	get("/worlds/renew", func(r *http.Request) (any, error) { return a.renewal(time.Now()) })
	get("/files", func(r *http.Request) (any, error) { return a.listFiles(r.FormValue("path")) })
	get("/files/text", func(r *http.Request) (any, error) { return a.readText(r.FormValue("path")) })
	get("/logs", func(r *http.Request) (any, error) { return a.logFiles() })
	get("/logs/read", func(r *http.Request) (any, error) {
		n, _ := strconv.Atoi(r.FormValue("n"))
		return a.readLog(r.FormValue("file"), r.FormValue("find"), r.FormValue("level"), n)
	})
	get("/mods", func(r *http.Request) (any, error) { return a.mods.list() })
	get("/mods/search", func(r *http.Request) (any, error) { return a.searchMods(r.Context(), r.FormValue("q")) })
	get("/mods/updates", func(r *http.Request) (any, error) { return a.updates(r.Context()) })
	get("/pack", func(r *http.Request) (any, error) { return a.packState(), nil })
	get("/pack/files", func(r *http.Request) (any, error) { return a.packFiles(r.Context()) })
	mux.HandleFunc("POST /pack/server", func(w http.ResponseWriter, r *http.Request) {
		var in packServer
		if decode(w, r, &in) {
			a.change(w, func() (any, error) { return ok, a.setPackServer(in) })
		}
	})
	get("/backups", func(r *http.Request) (any, error) { return listBackups(a.cfg.BackupDir) })

	mux.HandleFunc("GET /files/download", func(w http.ResponseWriter, r *http.Request) {
		p, err := cleanPath(r.FormValue("path"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		root, err := a.open()
		if err != nil {
			reply(w, nil, err)
			return
		}
		defer root.Close()
		f, fi, err := regular(root, p)
		if err != nil {
			reply(w, nil, err)
			return
		}
		defer f.Close()
		a.download(w, r, f, fi)
	})
	mux.HandleFunc("GET /worlds/download", func(w http.ResponseWriter, r *http.Request) { a.exportWorld(w, r, r.FormValue("name")) })
	mux.HandleFunc("GET /backups/download", func(w http.ResponseWriter, r *http.Request) {
		f, err := openBackup(a.cfg.BackupDir, r.FormValue("name"))
		a.sendFile(w, r, f, err)
	})
	mux.HandleFunc("GET /installer/download", func(w http.ResponseWriter, r *http.Request) {
		name := r.FormValue("name")
		for _, x := range a.packState().Files {
			if x.Name == name {
				f, err := os.OpenFile(filepath.Join(a.cfg.OutDir, name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
				a.sendFile(w, r, f, err)
				return
			}
		}
		reply(w, nil, errors.New("that installer isn't there any more"))
	})

	mux.HandleFunc("POST /command", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Line string
			Wait time.Duration
		}
		if decode(w, r, &in) {
			out, err := a.command(r.Context(), in.Line, min(in.Wait, 8*time.Second))
			reply(w, out, err)
		}
	})
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.ParseInt(r.FormValue("offset"), 10, 64)
		if err == nil {
			err = a.piece(r.FormValue("id"), n, r.Body)
		}
		reply(w, ok, err)
	})
	mux.HandleFunc("POST /props", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Changes map[string]string
			Running bool
		}
		if decode(w, r, &in) {
			a.change(w, func() (any, error) { return ok, a.changeProps(in.Changes, in.Running) })
		}
	})
	mux.HandleFunc("POST /before-start", func(w http.ResponseWriter, r *http.Request) {
		a.change(w, func() (any, error) { return ok, a.applyPending() })
	})
	mux.HandleFunc("POST /files/text", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path, Text, Was string }
		if decodeBig(w, r, &in, 3*maxText) {
			a.change(w, func() (any, error) { return a.saveText(in.Path, in.Text, in.Was) })
		}
	})
	mux.HandleFunc("POST /files/{step}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path, To, Upload string
			Replace          bool
		}
		if !decode(w, r, &in) {
			return
		}
		a.change(w, func() (any, error) {
			if r.PathValue("step") == "put" {
				return ok, a.putFile(in.Upload, in.Path, in.Replace)
			}
			return ok, a.fileStep(r.PathValue("step"), in.Path, in.To)
		})
	})
	mux.HandleFunc("POST /worlds/{step}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Upload, To, Seed string }
		if !decode(w, r, &in) {
			return
		}
		a.change(w, func() (any, error) {
			switch r.PathValue("step") {
			case "renew":
				return ok, a.renew(renewal{in.Name, in.To}, in.Seed)
			case "import":
				return ok, a.importWorld(r.Context(), in.Upload, in.Name)
			case "delete":
				if err := checkWorld(in.Name); err != nil {
					return nil, err
				}
				if _, err := os.Lstat(filepath.Join(a.cfg.ServerDir, in.Name, "level.dat")); err != nil {
					return nil, errors.New("that world isn't there")
				}
				return ok, a.fileStep("delete", in.Name, "")
			}
			return nil, errors.New("unknown step")
		})
	})
	mux.HandleFunc("POST /mods/{step}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			File, Upload, Replace, Project string
			Files                          []string
			Enabled, Anyway                bool
		}
		if !decode(w, r, &in) {
			return
		}
		if !a.busy.TryLock() {
			reply(w, nil, errBusy)
			return
		}
		defer a.busy.Unlock()
		var v any = ok
		var err error
		switch r.PathValue("step") {
		case "add":
			var tmp string
			if tmp, err = a.uploadPath(in.Upload); err != nil {
				break
			}
			var asks bool
			if v, asks, err = a.add(r.Context(), tmp, in.File, in.Replace, in.Anyway); !asks {
				os.Remove(tmp) // otherwise it stays, so saying yes doesn't mean sending it again
			}
		case "enable":
			err = a.mods.enable(in.File, in.Enabled)
		case "remove":
			err = a.mods.remove(in.File)
		case "install":
			v, err = a.install(r.Context(), in.Project)
		case "update":
			v, err = a.update(r.Context(), in.Files)
		case "drop":
			_, _, err = a.writePack(r.Context(), change{drop: in.File})
		default:
			err = errors.New("unknown step")
		}
		reply(w, v, err)
	})
	mux.HandleFunc("POST /restore/{step}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Scope string }
		if !decode(w, r, &in) {
			return
		}
		if in.Scope != "world" {
			in.Scope = "all"
		}
		a.change(w, func() (any, error) {
			level := a.level()
			switch r.PathValue("step") {
			case "prepare":
				return ok, a.rest.prepare(r.Context(), in.Name, in.Scope, level)
			case "commit":
				return ok, a.rest.commit(in.Name, in.Scope, level)
			case "undo":
				return ok, a.rest.undo(level)
			case "recover":
				return ok, a.rest.recover()
			}
			return nil, errors.New("unknown step")
		})
	})
	return mux
}

var ok = map[string]bool{"ok": true}

func (a *Agent) sendFile(w http.ResponseWriter, r *http.Request, f *os.File, err error) {
	if err != nil {
		reply(w, nil, errors.New("that file can't be opened"))
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		reply(w, nil, errors.New("that file can't be opened"))
		return
	}
	a.download(w, r, f, fi)
}

var errBusy = errors.New("another change is still running, so try again in a moment")

func (a *Agent) change(w http.ResponseWriter, f func() (any, error)) {
	if !a.busy.TryLock() {
		reply(w, nil, errBusy)
		return
	}
	defer a.busy.Unlock()
	v, err := f()
	reply(w, v, err)
}

// command sends one line and returns what the console printed next.
func (a *Agent) command(ctx context.Context, line string, wait time.Duration) ([]Line, error) {
	from := a.tail.last()
	if err := sendConsole(ctx, a.cfg, line); err != nil {
		return nil, err
	}
	if wait <= 0 {
		return []Line{}, nil
	}
	out := a.tail.after(from, 50, wait, ctx.Done())
	if len(out) > 0 {
		time.Sleep(300 * time.Millisecond)
		a.tail.poll()
		out = a.tail.after(from, 50, 0, nil)
	}
	return out, nil
}

func levelName(props map[string]string) string {
	l := props["level-name"]
	if l == "" || l == "." || l == ".." || strings.ContainsAny(l, "/\\\x00") {
		return "world"
	}
	return l
}

func (a *Agent) level() string { return levelName(a.props()) }

// Person is one name on one of the server's lists.
type Person struct {
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"`
	Since  string `json:"since,omitempty"`
}

type People struct {
	Whitelist []Person `json:"whitelist"`
	Ops       []Person `json:"ops"`
	Banned    []Person `json:"banned"`
	BannedIPs []Person `json:"bannedIps"`
}

func (a *Agent) people() People {
	return People{a.names("whitelist.json"), a.names("ops.json"), a.names("banned-players.json"), a.names("banned-ips.json")}
}

func (a *Agent) names(file string) []Person {
	out := []Person{}
	b, err := os.ReadFile(filepath.Join(a.cfg.ServerDir, file))
	if err != nil {
		return out
	}
	var list []struct{ Name, IP, Reason, Source, Created string }
	if json.Unmarshal(b, &list) != nil {
		return out
	}
	for _, x := range list {
		if x.Name == "" {
			x.Name = x.IP
		}
		if x.Name = cleanLine(x.Name); x.Name != "" {
			out = append(out, Person{x.Name, cleanLine(x.Reason), cleanLine(x.Source), cleanLine(x.Created)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (a *Agent) state() AgentState {
	props := a.props()
	logs := a.tail.summary()
	s := AgentState{
		Name:      motd(props["motd"]),
		World:     levelName(props),
		Stopping:  logs.Stopping,
		LagHour:   logs.LagHour,
		LastError: logs.LastError,
		Port:      25565,
	}
	s.Minecraft, s.Loader = a.versions()
	if fi, err := os.Stat(a.cfg.ServerDir); err == nil && fi.IsDir() {
		s.Installed = true
	}
	if b, err := os.ReadFile(filepath.Join(a.cfg.ServerDir, "eula.txt")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
			if strings.EqualFold(strings.TrimSpace(k), "eula") {
				s.EULA = !strings.EqualFold(strings.TrimSpace(v), "false")
			}
		}
	}
	if p, err := strconv.Atoi(props["server-port"]); err == nil && p > 0 && p < 65536 {
		s.Port = p
	}
	s.DiskTotal, s.DiskFree = diskSpace(a.cfg.WorkDir)
	s.WorldBytes = a.size(filepath.Join(a.cfg.ServerDir, s.World))
	s.NoWorld = a.noWorld(s.World)
	s.Pending = len(a.pending()) > 0
	if fi, err := os.Stat(a.packPath()); err == nil {
		s.Pack = fi.ModTime()
	}
	s.Players = PlayersState{Online: []OnlinePlayer{}, Enforced: props["white-list"] == "true"}
	s.Players.Max, _ = strconv.Atoi(props["max-players"])
	host := props["server-ip"]
	if host == "" {
		host = "127.0.0.1"
	}
	if p := a.ping(host, s.Port); p != nil {
		s.Answering = true
		s.PingMS, s.Asked = p.Took.Milliseconds(), p.At
		s.Players.Count, s.Players.Max = p.Online, p.Max
		s.Players.Online = whoIsOn(p, logs.Online)
		if s.Minecraft == "" {
			s.Minecraft = cleanLine(p.Version)
		}
	} else if props["enable-status"] == "false" && logs.Ready {
		// The server was told not to answer, so its log has to do.
		s.Answering, s.Asked = true, time.Now()
		s.Players.Count = len(logs.Online)
		s.Players.Online = whoIsOn(&Ping{Online: len(logs.Online)}, logs.Online)
	}
	a.mu.Lock()
	start := a.atStart
	s.Opened = a.opened
	a.mu.Unlock()
	if logs.Level != "" {
		s.Opened = logs.Level
	}
	s.ModsChanged = start != "" && start != a.mods.fingerprint()+"."
	if last := a.rest.last(); last != nil && last.Name != "in progress" {
		s.Restore = last
	}
	return s
}

// whoIsOn prefers the server's own list. That one stops at 12 names and
// leaves out players who hide themselves, so the log fills the gaps.
func whoIsOn(p *Ping, logged map[string]time.Time) []OnlinePlayer {
	seen := map[string]bool{}
	out := []OnlinePlayer{}
	add := func(name string) {
		if seen[name] || len(out) >= p.Online {
			return
		}
		seen[name] = true
		o := OnlinePlayer{Name: name}
		if t, ok := logged[name]; ok && !t.IsZero() {
			o.Since = &t
		}
		out = append(out, o)
	}
	for _, n := range p.Names {
		add(n)
	}
	rest := make([]string, 0, len(logged))
	for n := range logged {
		rest = append(rest, n)
	}
	sort.Strings(rest)
	for _, n := range rest {
		add(n)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (a *Agent) ping(host string, port int) *Ping {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.pingedAt) < 1500*time.Millisecond {
		return a.pinged
	}
	p, err := ping(host, port, 2*time.Second)
	if err != nil {
		p = nil
	}
	a.pinged, a.pingedAt = p, time.Now()
	return p
}

var reFormat = regexp.MustCompile("\u00a7.")

// motd is the server's own name, without Minecraft's colour codes.
func motd(s string) string {
	s = strings.TrimSpace(cleanLine(reFormat.ReplaceAllString(strings.ReplaceAll(s, "\n", " "), "")))
	if s == "" || s == "A Minecraft Server" {
		return "Minecraft server"
	}
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40]) + "…"
	}
	return s
}

// serverStarted remembers which mods this run of the server loaded and which
// world it opened. The note is kept on disk, tied to the log file, so it
// survives our own restarts. A log that starts over at midnight belongs to the
// same run, and so does the note.
func (a *Agent) serverStarted() {
	a.noteMu.Lock()
	defer a.noteMu.Unlock()
	a.tail.mu.Lock()
	id, fresh := strconv.FormatUint(a.tail.inode, 10)+"|"+a.tail.first, a.tail.fresh
	a.tail.mu.Unlock()
	if !fresh {
		id += "|goes on"
	}
	path := filepath.Join(a.cfg.WorkDir, "mods-at-start.json")
	var note struct{ Log, Mods, World string }
	if b, err := os.ReadFile(path); err != nil || json.Unmarshal(b, &note) != nil {
		note.Mods = ""
	}
	if note.Log != id {
		if fresh || note.Mods == "" {
			note.Mods, note.World = a.mods.fingerprint()+".", a.level()
		}
		note.Log = id
		b, _ := json.Marshal(note)
		os.WriteFile(path, b, 0o600)
	}
	a.mu.Lock()
	a.atStart, a.opened = note.Mods, note.World
	a.mu.Unlock()
}

// guarded runs when the console says that the whitelist is on or off now. An
// older choice on the Properties page may still wait for a restart, and would
// undo it then. When the whitelist was on already, the server writes nothing,
// so the file gets it from here.
func (a *Agent) guarded(on bool) {
	a.busy.Lock()
	defer a.busy.Unlock()
	v := strconv.FormatBool(on)
	if _, waits := a.pending()["white-list"]; !waits && a.props()["white-list"] == v {
		return
	}
	if err := a.changeProps(map[string]string{"white-list": v}, false); err != nil {
		log.Printf("couldn't note that the whitelist is %s: %v", map[bool]string{true: "on", false: "off"}[on], err)
	}
}

// The helpers below are shared by both processes.

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeBig(w, r, v, 64<<10)
}

func decodeBig(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that request couldn't be read"})
		return false
	}
	return true
}
