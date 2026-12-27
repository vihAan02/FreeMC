package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Web answers the page on Vercel. It checks the password, records history
// and starts or stops three services. It can't open the server's files: for
// those it asks the agent, over a socket only it can reach.
type Web struct {
	cfg     Config
	auth    *Auth
	agent   *http.Client
	proxy   *httputil.ReverseProxy
	history *History

	mu     sync.Mutex
	meter  cpuMeter
	cached State
	at     time.Time
	op     Op
	built  time.Time // the mod list the last installer was made from
}

// State is what every part of the page shows.
type State struct {
	Phase     string      `json:"phase"`
	Since     *time.Time  `json:"since,omitempty"`
	Restarts  int         `json:"restarts"`
	BackingUp bool        `json:"backingUp"`
	Building  bool        `json:"building"`
	Build     string      `json:"build"` // ok, failed, none or missing
	Server    *AgentState `json:"server"`
	Host      Host        `json:"host"`
	Op        *Op         `json:"op"`
	Place     string      `json:"place"` // google, or empty when it isn't known
}

// Op is the one long job that may run at a time, or the last one that did.
type Op struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Step  string `json:"step"`
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"`
}

func runWeb(cfg Config) error {
	conf, err := tlsConfig(cfg.StateDir)
	if err != nil {
		return err
	}
	w := newWeb(cfg)
	if w.auth.stored() == "" {
		log.Print("no password is set yet, so nobody can sign in; run: sudo mcdash passwd")
	}
	w.built = w.loadBuilt()
	go w.finishInterrupted()
	go w.record()
	l, err := listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler: w.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0),
	}
	log.Printf("ready on %s", l.Addr())
	return srv.Serve(tls.NewListener(l, conf))
}

func newWeb(cfg Config) *Web {
	dial := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", cfg.AgentSock)
		},
		DisableCompression: true, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute,
	}
	return &Web{
		cfg: cfg, auth: newAuth(cfg.StateDir), agent: &http.Client{Transport: dial}, history: openHistory(cfg.StateDir),
		proxy: &httputil.ReverseProxy{
			Transport: dial, ErrorLog: log.New(io.Discard, "", 0),
			Rewrite: func(r *httputil.ProxyRequest) {
				r.Out.URL.Scheme, r.Out.URL.Host = "http", "agent"
				r.Out.Header.Del("Cookie")
			},
			ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, _ error) { reply(rw, nil, errAgent) },
		},
	}
}

var errAgent = errors.New("The part of the helper that handles files isn't answering.")

// ---- who gets in ----

// Whoever gets this far has already shown the page's certificate. What's
// left is to check that it's the owner's browser behind the page: every request
// needs a session, and only the password makes one.

const cookie = "__Host-mcdash"

func token(r *http.Request) string {
	if c, err := r.Cookie(cookie); err == nil {
		return c.Value
	}
	return ""
}

func setCookie(rw http.ResponseWriter, value string, age time.Duration) {
	c := &http.Cookie{Name: cookie, Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: int(age.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(rw, c)
}

// who is the visitor's own address, as Vercel saw it.
func who(r *http.Request) string {
	if ip := net.ParseIP(r.Header.Get("X-Visitor")); ip != nil {
		return ip.String()
	}
	return "unknown"
}

func (w *Web) handler() http.Handler {
	in := http.NewServeMux() // everything here needs a session
	for _, p := range []string{
		"GET /players", "GET /props", "GET /worlds", "GET /worlds/download", "GET /files", "GET /files/text", "GET /files/download",
		"GET /logs", "GET /logs/read", "GET /mods", "GET /mods/search", "GET /mods/updates", "GET /pack", "GET /pack/files", "GET /installer/download",
		"GET /backups", "GET /backups/download", "POST /upload", "POST /files/text", "POST /files/mkdir", "POST /files/put",
		"POST /worlds/import", "POST /mods/add", "POST /mods/enable", "POST /mods/install", "POST /mods/update", "POST /mods/drop", "POST /pack/server",
	} {
		in.HandleFunc(p, w.forward)
	}
	in.HandleFunc("GET /poll", w.poll)
	in.HandleFunc("GET /history", func(rw http.ResponseWriter, r *http.Request) {
		reply(rw, w.history.view(r.FormValue("range"), time.Now()), nil)
	})
	in.HandleFunc("POST /logout", func(rw http.ResponseWriter, r *http.Request) {
		w.auth.logout(token(r))
		setCookie(rw, "", 0)
		reply(rw, ok, nil)
	})
	in.HandleFunc("POST /power", w.power)
	in.HandleFunc("POST /command", w.command)
	in.HandleFunc("POST /player", w.player)
	in.HandleFunc("POST /whitelist", w.whitelist)
	in.HandleFunc("POST /tick", w.tick)
	in.HandleFunc("POST /props", w.props)
	in.HandleFunc("POST /worlds/use", w.useWorld)
	in.HandleFunc("POST /worlds/renew", w.renewWorld)
	in.HandleFunc("POST /worlds/delete", w.deleteWorld)
	in.HandleFunc("POST /files/delete", w.deleteFile)
	in.HandleFunc("POST /files/rename", w.renameFile)
	in.HandleFunc("POST /mods/remove", w.removeMod)
	in.HandleFunc("POST /installer/build", w.buildNow)
	in.HandleFunc("POST /backup", w.backupNow)
	in.HandleFunc("POST /restore", w.restore)
	in.HandleFunc("POST /undo", w.undo)

	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		// A form on another website can't add this header.
		if r.Method != http.MethodGet && r.Header.Get("X-Mcdash") != "1" {
			writeJSON(rw, http.StatusForbidden, map[string]string{"error": "That request came from another page."})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/login" {
			w.login(rw, r)
			return
		}
		if !w.auth.valid(token(r)) {
			writeJSON(rw, http.StatusUnauthorized, map[string]string{"error": "Sign in first."})
			return
		}
		in.ServeHTTP(rw, r)
		if r.Method == http.MethodPost {
			w.stale() // so the next look shows what this just changed
		}
	})
}

func (w *Web) stale() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.at = time.Time{}
}

func (w *Web) login(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !decode(rw, r, &in) {
		return
	}
	from := who(r)
	t, err := w.auth.login(from, in.Password)
	if err != nil {
		log.Printf("sign-in refused (%s)", from)
		code := http.StatusForbidden
		var wait errWait
		if errors.As(err, &wait) {
			code = http.StatusTooManyRequests
		}
		writeJSON(rw, code, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("signed in (%s)", from)
	setCookie(rw, t, sessionTotal)
	reply(rw, ok, nil)
}

// ---- talking to the agent ----

func (w *Web) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://agent"+path, body)
	if err != nil {
		return err
	}
	res, err := w.agent.Do(req)
	if err != nil {
		return errAgent
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) != nil || e.Error == "" {
			e.Error = "that didn't work"
		}
		return errors.New(e.Error)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

// forward hands a request to the agent as it is. Everything the page can ask
// for this way is on the list in handler.
func (w *Web) forward(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path != "/upload" || strings.HasSuffix(r.URL.Path, "/download") {
		log.Printf("%s %s (%s)", r.Method, r.URL.RequestURI(), who(r))
	}
	http.NewResponseController(rw).SetReadDeadline(time.Now().Add(5 * time.Minute))
	w.proxy.ServeHTTP(rw, r)
}

// ---- state ----

func (w *Web) state(ctx context.Context, maxAge time.Duration) State {
	w.mu.Lock()
	defer w.mu.Unlock()
	if time.Since(w.at) > maxAge {
		w.cached = w.look(ctx)
		w.cached.Host = w.meter.read()
		w.at = time.Now()
	}
	s := w.cached
	if w.op.ID != 0 {
		op := w.op
		s.Op = &op
	}
	return s
}

func (w *Web) look(ctx context.Context) State {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	s := State{Place: w.cfg.Place}
	var a AgentState
	if err := w.call(ctx, "GET", "/state", nil, &a); err == nil {
		s.Server = &a
	}
	units, err := showUnits(ctx, w.cfg.Service, w.cfg.BackupUnit, w.cfg.NightUnit, w.cfg.BuildUnit)
	if err != nil {
		s.Phase = "unknown"
		return s
	}
	u := units[w.cfg.Service]
	b := units[w.cfg.BackupUnit]
	s.BackingUp = b.busy() || units[w.cfg.NightUnit].busy()
	i := units[w.cfg.BuildUnit]
	s.Building = i.busy()
	switch {
	case i.Load != "loaded":
		s.Build = "missing"
	case i.Active == "failed":
		s.Build = "failed"
	default:
		s.Build = "ok"
	}
	s.Restarts = u.Restarts
	s.Phase = phase(u, s.Server, time.Now())
	if u.up() && !u.Since.IsZero() {
		s.Since = &u.Since
	}
	return s
}

func phase(u Unit, a *AgentState, now time.Time) string {
	switch {
	case u.Load == "not-found" || u.Load == "":
		return "missing"
	case u.Active == "failed":
		return "crashed"
	case u.Active == "inactive":
		return "stopped"
	case u.Active == "deactivating":
		return "stopping"
	case u.Sub == "auto-restart" || u.Sub == "auto-restart-queued":
		return "crashed"
	case a == nil:
		return "unknown"
	case a.Answering && a.Asked.After(u.Since):
		return "running" // and not an answer from before a restart
	case a.Stopping:
		return "stopping"
	case u.up() && now.Sub(u.Since) > 10*time.Minute:
		return "silent"
	}
	return "starting"
}

// poll is what the page asks every second or two: the state, and the console
// lines since last time.
func (w *Web) poll(rw http.ResponseWriter, r *http.Request) {
	out := struct {
		State
		Log LogPage `json:"log"`
	}{State: w.state(r.Context(), 900*time.Millisecond)}
	after, _ := strconv.ParseInt(r.FormValue("after"), 10, 64)
	if w.call(r.Context(), "GET", fmt.Sprintf("/log?after=%d", after), nil, &out.Log) == nil && out.Log.Boot != r.FormValue("boot") && after != 0 {
		// The agent restarted and counts from one again.
		w.call(r.Context(), "GET", "/log?after=0", nil, &out.Log)
	}
	reply(rw, out, nil)
}

// ---- asking first ----

// Ask is a question that has to be answered before a step runs. The server
// decides when to ask, not the page. The token covers what was shown, so if
// that changes in the meantime, such as one more player joining, it asks
// again.
type Ask struct {
	Title   string      `json:"title"`
	Body    string      `json:"body"`
	Action  string      `json:"action"`
	Danger  bool        `json:"danger"`
	Options []AskOption `json:"options,omitempty"`
	Token   string      `json:"token"`
}

type AskOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Hint  string `json:"hint"`
}

func confirmed(rw http.ResponseWriter, given string, a Ask) bool {
	a.Token = short(a.Title + "\x00" + a.Body + "\x00" + a.Action)
	if given == a.Token {
		return true
	}
	writeJSON(rw, http.StatusConflict, map[string]any{"ask": a})
	return false
}

func names(list []OnlinePlayer, count int) string {
	var n []string
	for _, p := range list {
		n = append(n, p.Name)
	}
	if extra := count - len(n); extra > 0 {
		if len(n) == 0 {
			return plural(count, "player")
		}
		n = append(n, plural(extra, "other"))
	}
	switch len(n) {
	case 0:
		return ""
	case 1:
		return n[0]
	}
	return strings.Join(n[:len(n)-1], ", ") + " and " + n[len(n)-1]
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func areOnline(count int) string {
	if count == 1 {
		return " is online"
	}
	return " are online"
}

func (s State) online() (string, int) {
	if s.Server == nil {
		return "", 0
	}
	p := s.Server.Players
	return names(p.Online, p.Count), p.Count
}

// ---- long jobs ----

var errOp = errors.New("Something else is still running. Try again when it's done.")

func (w *Web) begin(kind, step string, job func(ctx context.Context, step func(string)) (string, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.op.ID != 0 && !w.op.Done {
		return errOp
	}
	id := time.Now().UnixMilli()
	w.op = Op{ID: id, Kind: kind, Step: step}
	w.at = time.Time{}
	go func() {
		// Not tied to the browser: closing the page doesn't stop a restore.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		note, err := job(ctx, func(s string) {
			w.mu.Lock()
			w.op.Step = s
			w.at = time.Time{}
			w.mu.Unlock()
		})
		w.mu.Lock()
		defer w.mu.Unlock()
		w.op.Done, w.op.Note = true, note
		if err != nil {
			w.op.Error = sentence(err.Error())
			log.Printf("%s failed: %v", kind, err)
		} else {
			log.Printf("%s finished", kind)
		}
		w.at = time.Time{}
	}()
	return nil
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.ContainsAny(s[len(s)-1:], ".!?") {
		s += "."
	}
	return s
}

func (w *Web) done(rw http.ResponseWriter, err error) { reply(rw, ok, err) }

type powerAsk struct {
	Action, Confirm string
	Seed            *string // these two are for a start that makes the first world
	Ahead           int
}

func (w *Web) power(rw http.ResponseWriter, r *http.Request) {
	var in powerAsk
	if decode(rw, r, &in) {
		w.doPower(rw, r, in, false)
	}
}

var errEULA = errors.New("Minecraft won't start until you accept its EULA. That's yours to do once: read it at aka.ms/MinecraftEULA, then change false to true in eula.txt.")

var errBackup = errors.New("A backup is running. Try again when it's done.")

func (w *Web) doPower(rw http.ResponseWriter, r *http.Request, in powerAsk, always bool) {
	action := in.Action
	s := w.state(r.Context(), 0)
	if s.BackingUp {
		reply(rw, nil, errBackup)
		return
	}
	if action != "stop" && s.Server != nil && !s.Server.EULA {
		reply(rw, nil, errEULA)
		return
	}
	on, count := s.online()
	switch action {
	case "start":
	case "stop", "restart":
		if count > 0 || always {
			a := Ask{Title: "Stop the server?", Action: "Stop server", Danger: true, Body: "Nobody can play until you start it again."}
			if action == "restart" {
				a = Ask{Title: "Restart the server?", Action: "Restart", Danger: true, Body: "It's back once it has loaded again."}
			}
			if count > 0 {
				a.Body = on + areOnline(count) + " and will be disconnected. " + a.Body
			}
			if !confirmed(rw, in.Confirm, a) {
				return
			}
		}
	default:
		reply(rw, nil, errors.New("That isn't something the server can do."))
		return
	}
	log.Printf("%s (%s)", action, who(r))
	if action == "start" && s.Server != nil && s.Server.NoWorld && s.off() {
		w.firstWorld(rw, r, in, s)
		return
	}
	step := map[string]string{"start": "Starting", "stop": "Saving the world and stopping", "restart": "Saving the world and restarting"}[action]
	w.done(rw, w.begin(action, step, func(ctx context.Context, say func(string)) (string, error) {
		if action == "stop" {
			return "", control(ctx, "stop", w.cfg.Service)
		}
		if action == "restart" {
			if err := control(ctx, "stop", w.cfg.Service); err != nil {
				return "", err
			}
			say("Starting")
		}
		return "", w.start(ctx)
	}))
}

// start puts saved settings in place first, since the server may have
// written its old ones over them while it ran.
func (w *Web) start(ctx context.Context) error {
	if err := w.call(ctx, "POST", "/before-start", struct{}{}, nil); err != nil {
		log.Printf("settings weren't put in place: %v", err)
	}
	return control(ctx, "start", w.cfg.Service)
}

func (w *Web) command(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Line, Confirm string }
	if !decode(rw, r, &in) {
		return
	}
	line, err := checkCommand(in.Line)
	if err != nil {
		reply(rw, nil, errors.New(sentence(err.Error())))
		return
	}
	// Typed into the console, "stop" would look like a crash to Ubuntu and
	// could bring the server straight back up.
	if strings.EqualFold(line, "stop") {
		w.doPower(rw, r, powerAsk{Action: "stop", Confirm: in.Confirm}, true)
		return
	}
	log.Printf("console command %q (%s)", line, who(r))
	w.done(rw, w.call(r.Context(), "POST", "/command", map[string]any{"line": line}, nil))
}

var reAnswer = regexp.MustCompile(`(?i)whitelist|operator|kicked|banned|does not exist|no player|nothing changed|unknown|game mode|whisper|invalid`)

// ask sends a command and picks the server's answer out of the console.
func (w *Web) ask(ctx context.Context, line string, wait time.Duration) (string, error) {
	var out []Line
	if err := w.call(ctx, "POST", "/command", map[string]any{"line": line, "wait": wait}, &out); err != nil {
		return "", errors.New(sentence(err.Error()))
	}
	for _, l := range out {
		m := reLine.FindStringSubmatch(l.Text)
		if m == nil || strings.HasPrefix(m[6], "<") || strings.HasPrefix(m[6], "[") || strings.HasPrefix(m[6], "*") {
			continue
		}
		if reAnswer.MatchString(m[6]) {
			return m[6], nil
		}
	}
	return "Sent. The console shows what the server said.", nil
}

func (w *Web) needRunning(rw http.ResponseWriter, r *http.Request) (State, bool) {
	s := w.state(r.Context(), time.Second)
	if s.Phase != "running" {
		reply(rw, nil, errors.New("The server has to be running for this."))
		return s, false
	}
	return s, true
}

var modes = map[string]bool{"survival": true, "creative": true, "adventure": true, "spectator": true}

func (w *Web) player(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Action, Name, Text, Confirm string }
	if !decode(rw, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	address := in.Action == "ban-ip" || in.Action == "pardon-ip"
	if !address && !reName.MatchString(in.Name) {
		reply(rw, nil, errors.New("Minecraft names are 1 to 16 letters, numbers or underscores."))
		return
	}
	if address && net.ParseIP(in.Name) == nil {
		reply(rw, nil, errors.New("That isn't an IP address."))
		return
	}
	text := strings.TrimSpace(in.Text)
	if text != "" {
		if _, err := checkCommand(text); err != nil {
			reply(rw, nil, fmt.Errorf("That has to be one line of plain text, up to %d characters.", maxCommand))
			return
		}
		text = " " + text
	}
	var line string
	var a *Ask
	switch in.Action {
	case "allow":
		line = "whitelist add " + in.Name
	case "disallow":
		line = "whitelist remove " + in.Name
	case "deop", "pardon", "pardon-ip":
		line = in.Action + " " + in.Name
	case "op":
		line = "op " + in.Name
		a = &Ask{Title: "Make " + in.Name + " an operator?", Action: "Make operator",
			Body: "Operators can run any command in the game, including giving items, banning players and stopping the server."}
	case "kick":
		line = "kick " + in.Name + text
		a = &Ask{Title: "Kick " + in.Name + "?", Action: "Kick", Body: "They're disconnected now, and can join again."}
	case "ban", "ban-ip":
		line = in.Action + " " + in.Name + text
		a = &Ask{Title: "Ban " + in.Name + "?", Action: "Ban", Body: "They're disconnected and can't join again until you unban them."}
	case "tell":
		if text == "" {
			reply(rw, nil, errors.New("Type a message first."))
			return
		}
		line = "tell " + in.Name + text
	case "mode":
		if !modes[in.Text] {
			reply(rw, nil, errors.New("That isn't a game mode."))
			return
		}
		line = "gamemode " + in.Text + " " + in.Name
	default:
		reply(rw, nil, errors.New("That isn't something the server can do."))
		return
	}
	if _, ok := w.needRunning(rw, r); !ok {
		return
	}
	if a != nil {
		a.Danger = true
		if !confirmed(rw, in.Confirm, *a) {
			return
		}
	}
	log.Printf("%s (%s)", line, who(r))
	msg, err := w.ask(r.Context(), line, 6*time.Second)
	reply(rw, map[string]string{"message": msg}, err)
}

func (w *Web) whitelist(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool
		Confirm string
	}
	if !decode(rw, r, &in) {
		return
	}
	if _, ok := w.needRunning(rw, r); !ok {
		return
	}
	line := "whitelist on"
	if !in.Enabled {
		line = "whitelist off"
		if !confirmed(rw, in.Confirm, Ask{
			Title: "Turn the whitelist off?", Action: "Turn off", Danger: true,
			Body: "Anyone who finds the server's address will be able to join.",
		}) {
			return
		}
	}
	log.Printf("%s (%s)", line, who(r))
	msg, err := w.ask(r.Context(), line, 3*time.Second)
	reply(rw, map[string]string{"message": msg}, err)
}

var reTick = regexp.MustCompile(`Average time per tick: ([\d.]+) ?ms`)

// tick asks the game how long one step of the world takes. It has 50 ms.
func (w *Web) tick(rw http.ResponseWriter, r *http.Request) {
	if _, ok := w.needRunning(rw, r); !ok {
		return
	}
	var out []Line
	if err := w.call(r.Context(), "POST", "/command", map[string]any{"line": "tick query", "wait": 4 * time.Second}, &out); err != nil {
		reply(rw, nil, err)
		return
	}
	for _, l := range out {
		if m := reTick.FindStringSubmatch(l.Text); m != nil {
			ms, _ := strconv.ParseFloat(m[1], 64)
			reply(rw, map[string]float64{"ms": ms, "tps": min(20, 1000/max(ms, 0.001))}, nil)
			return
		}
	}
	reply(rw, nil, errors.New("This Minecraft version can't report its speed. That arrived in 1.20.3."))
}

// ---- settings, worlds, files and mods ----

func (w *Web) isUp(ctx context.Context) bool {
	p := w.state(ctx, 0).Phase
	return p != "stopped" && p != "crashed" && p != "missing"
}

func (w *Web) props(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Changes map[string]string }
	if !decode(rw, r, &in) {
		return
	}
	keys := []string{}
	for k := range in.Changes {
		keys = append(keys, k)
	}
	log.Printf("settings %q (%s)", keys, who(r))
	reply(rw, ok, w.call(r.Context(), "POST", "/props", map[string]any{"changes": in.Changes, "running": w.isUp(r.Context())}, nil))
}

// off is true when the server isn't running. After a crash, Ubuntu may be
// about to start it again.
func (s State) off() bool { return s.Phase == "stopped" || s.Phase == "crashed" }

// fresh is what someone wants of a world that's about to be made.
type fresh struct {
	Seed  string
	Ahead int // how far out Chunky makes the map ahead of time, in blocks, or 0
}

var errChunky = errors.New("Chunky isn't on the server. Add it on the Mods page first.")

// check runs before anything changes, so that nobody gets a world without the
// map they asked for.
func (w *Web) check(ctx context.Context, f *fresh, s State) error {
	f.Seed = strings.TrimSpace(f.Seed) // the game does that too
	if utf8.RuneCountInString(f.Seed) > 100 || strings.ContainsFunc(f.Seed, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
		return errors.New("A seed is one line of up to 100 characters.")
	}
	if f.Ahead == 0 {
		return nil
	}
	if f.Ahead < 500 || f.Ahead > 10000 {
		return errors.New("The map can be made ahead for 500 to 10,000 blocks each way.")
	}
	if s.Server != nil && !s.Server.EULA {
		return errEULA
	}
	var mods []Mod
	if err := w.call(ctx, "GET", "/mods", nil, &mods); err != nil {
		return err
	}
	if !slices.ContainsFunc(mods, func(m Mod) bool { return m.ID == "chunky" && m.Enabled }) {
		return errChunky
	}
	return nil
}

// words tells what will be made. A yes only counts for what was shown, so
// everything that was filled in has to be in here.
func (f fresh) words() string {
	s := "The seed is random."
	if f.Seed != "" {
		s = "The seed is \u201c" + f.Seed + "\u201d."
	}
	if f.Ahead > 0 {
		s += " Then Chunky makes the map ahead, " + thousands(f.Ahead) + " blocks each way."
	}
	return s
}

func thousands(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// before tells what happens to the server first, for a change of worlds.
// makes is set when a new world comes out of it.
func (s State) before(f fresh, makes bool) (body string, disconnects bool) {
	on, count := s.online()
	switch {
	case count > 0:
		return on + areOnline(count) + " and will be disconnected while the server restarts. ", true
	case !s.off():
		return "The server restarts. ", false
	case makes && f.Ahead > 0:
		return "The server starts, to make the new world. ", false
	case makes:
		return "The server makes the new world the next time it starts. ", false
	}
	return "", false
}

// mapAhead waits for a new world and tells Chunky to make its map. ready says
// whether the world got that far.
func (w *Web) mapAhead(ctx context.Context, ahead int, say func(string)) (ready bool, err error) {
	if ahead == 0 {
		return true, nil
	}
	lines := []string{fmt.Sprintf("chunky radius %d", ahead), "chunky start", "chunky confirm"}
	// If a task from another world was never finished, start waits for the
	// confirm. If not, the confirm does nothing.
	todo := "type these in the console, one at a time: " + strings.Join(lines, ", ")
	if err := w.untilRunning(ctx); err != nil {
		return false, fmt.Errorf("%w. Chunky hasn't made the map yet. Once the server runs, %s", err, todo)
	}
	say("Asking Chunky to make the map")
	if err := w.tellChunky(ctx, lines); err != nil {
		return true, fmt.Errorf("the new world is ready, but Chunky couldn't be told to make the map: %s. To do it yourself, %s", strings.TrimRight(err.Error(), "."), todo)
	}
	return true, nil
}

// tellChunky types the lines, then looks for the first answer. A mod that's in
// the folder can still have failed to load.
func (w *Web) tellChunky(ctx context.Context, lines []string) error {
	var page LogPage
	if err := w.call(ctx, "GET", "/log?after=0", nil, &page); err != nil {
		return err
	}
	last := int64(0)
	if n := len(page.Lines); n > 0 {
		last = page.Lines[n-1].N
	}
	for _, l := range lines {
		if err := w.call(ctx, "POST", "/command", map[string]any{"line": l}, nil); err != nil {
			return err
		}
	}
	// A server that has just made a world can take a while to answer. When it
	// says nothing at all, there's nothing to report either.
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(400 * time.Millisecond) {
		if err := w.call(ctx, "GET", fmt.Sprintf("/log?after=%d", last), nil, &page); err != nil {
			return err
		}
		for _, x := range page.Lines {
			m := reLine.FindStringSubmatch(x.Text)
			if m == nil || strings.HasPrefix(m[6], "<") {
				continue
			}
			if strings.HasPrefix(m[6], "Unknown or incomplete command") {
				return errors.New("the server doesn't know its commands")
			}
			if strings.Contains(strings.ToLower(m[6]), "chunky") {
				return nil
			}
		}
	}
	return nil
}

// untilRunning waits for a server that was just started. If it goes down on
// the way, Ubuntu starts it again and again, so once is enough to give up.
func (w *Web) untilRunning(ctx context.Context) error {
	restarts := -1
	for end := time.Now().Add(15 * time.Minute); time.Now().Before(end); {
		s := w.state(ctx, 0)
		if restarts < 0 && s.Phase != "unknown" {
			restarts = s.Restarts
		}
		switch {
		case s.Phase == "crashed", restarts >= 0 && s.Restarts > restarts:
			return errors.New("the server went down while it was making the new world, and its console shows why")
		case s.Phase == "stopped":
			return errors.New("the server was stopped while it was making the new world")
		case s.Phase == "running":
			return nil
		case s.Phase == "silent":
			return errors.New("the new world still isn't ready")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errors.New("the new world still isn't ready")
}

// firstWorld starts a server that has no world yet.
func (w *Web) firstWorld(rw http.ResponseWriter, r *http.Request, in powerAsk, s State) {
	f := fresh{Ahead: in.Ahead}
	if in.Seed != nil {
		f.Seed = *in.Seed
	}
	if err := w.check(r.Context(), &f, s); err != nil {
		reply(rw, nil, err)
		return
	}
	w.done(rw, w.begin("start", "Making the new world", func(ctx context.Context, say func(string)) (string, error) {
		err := w.swapFiles(ctx, say, swap{what: "worlds", starting: "Making the new world", start: true, change: func() error {
			if in.Seed == nil {
				return nil
			}
			return w.call(ctx, "POST", "/props", map[string]any{"changes": map[string]string{"level-seed": f.Seed}}, nil)
		}})
		if err == nil {
			_, err = w.mapAhead(ctx, f.Ahead, say)
		}
		return "", err
	}))
}

// useWorld points the server at another world. A name that has no folder yet
// makes a new one, from the seed if there is one.
func (w *Web) useWorld(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		fresh
		Name, Confirm string
		New           bool
	}
	if !decode(rw, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := checkWorld(in.Name); err != nil {
		reply(rw, nil, errors.New(sentence(err.Error())))
		return
	}
	var list []World
	if err := w.call(r.Context(), "GET", "/worlds", nil, &list); err != nil {
		reply(rw, nil, err)
		return
	}
	exists := false
	for _, x := range list {
		exists = exists || strings.EqualFold(x.Name, in.Name)
	}
	if exists == in.New {
		reply(rw, nil, map[bool]error{true: errors.New("There's already a world with that name."), false: errors.New("That world isn't there any more.")}[in.New])
		return
	}
	s := w.state(r.Context(), 0)
	if s.BackingUp {
		reply(rw, nil, errBackup)
		return
	}
	if !in.New {
		in.fresh = fresh{}
	} else if err := w.check(r.Context(), &in.fresh, s); err != nil {
		reply(rw, nil, err)
		return
	}
	first, disconnects := s.before(in.fresh, in.New)
	a := Ask{Title: "Switch to " + in.Name + "?", Action: "Switch", Danger: disconnects, Body: first + "The world you have now stays where it is, and you can switch back."}
	changes := map[string]string{"level-name": in.Name}
	starting := "Starting"
	if in.New {
		a.Title, a.Action = "Create "+in.Name+"?", "Create"
		a.Body = first + in.words() + " The world you have now stays where it is, and you can switch back."
		changes["level-seed"] = in.Seed
		starting = "Making the new world"
	}
	if !confirmed(rw, in.Confirm, a) {
		return
	}
	log.Printf("use world %q (%s)", in.Name, who(r))
	w.done(rw, w.begin("world", "Switching worlds", func(ctx context.Context, say func(string)) (string, error) {
		err := w.swapFiles(ctx, say, swap{what: "worlds", name: in.Name, starting: starting, start: in.Ahead > 0, change: func() error {
			return w.call(ctx, "POST", "/props", map[string]any{"changes": changes}, nil)
		}})
		if err == nil {
			_, err = w.mapAhead(ctx, in.Ahead, say)
		}
		return in.Name, err
	}))
}

// renewWorld makes the world in use again. The old one stays, under a name
// with the date.
func (w *Web) renewWorld(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		fresh
		Confirm string
	}
	if !decode(rw, r, &in) {
		return
	}
	s := w.state(r.Context(), 0)
	if s.BackingUp {
		reply(rw, nil, errBackup)
		return
	}
	var old renewal
	if err := w.call(r.Context(), "GET", "/worlds/renew", nil, &old); err != nil {
		reply(rw, nil, errors.New(sentence(err.Error())))
		return
	}
	if err := w.check(r.Context(), &in.fresh, s); err != nil {
		reply(rw, nil, err)
		return
	}
	first, _ := s.before(in.fresh, true)
	if !confirmed(rw, in.Confirm, Ask{Title: "Regenerate " + old.Name + "?", Action: "Regenerate", Danger: true,
		Body: first + "Everyone starts over in a new world, with an empty inventory. " + in.words() + " The old world stays, as \u201c" + old.To + "\u201d, and you can switch back to it."}) {
		return
	}
	log.Printf("regenerate world %q, the old one is %q now (%s)", old.Name, old.To, who(r))
	step := "Setting the old world aside"
	if !s.off() {
		step = "Saving the world and stopping"
	}
	w.done(rw, w.begin("renew", step, func(ctx context.Context, say func(string)) (string, error) {
		aside := false
		err := w.swapFiles(ctx, say, swap{what: "worlds", name: old.Name, doing: "Setting the old world aside", starting: "Making the new world", start: in.Ahead > 0, change: func() error {
			err := w.call(ctx, "POST", "/worlds/renew", map[string]string{"name": old.Name, "to": old.To, "seed": in.Seed}, nil)
			aside = err == nil
			return err
		}})
		ready := false
		if err == nil {
			ready, err = w.mapAhead(ctx, in.Ahead, say)
		}
		if err != nil && aside && !ready {
			err = fmt.Errorf("%s. The old world is safe, as \u201c%s\u201d on the Worlds page", strings.TrimRight(err.Error(), "."), old.To)
		}
		return old.To, err
	}))
}

func (w *Web) deleteWorld(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Confirm string }
	if !decode(rw, r, &in) {
		return
	}
	s := w.state(r.Context(), 0)
	if s.Server == nil {
		reply(rw, nil, errAgent)
		return
	}
	if strings.EqualFold(in.Name, s.Server.World) {
		reply(rw, nil, errors.New("The server uses this world. Switch to another one first."))
		return
	}
	if !s.off() && strings.EqualFold(in.Name, s.Server.Opened) {
		reply(rw, nil, errors.New("The running server still has this world open. Restart the server first."))
		return
	}
	if !confirmed(rw, in.Confirm, Ask{Title: "Delete " + in.Name + "?", Action: "Delete world", Danger: true,
		Body: "Everything built in it is gone for good, except in backups made while it was there."}) {
		return
	}
	log.Printf("delete world %q (%s)", in.Name, who(r))
	reply(rw, ok, w.call(r.Context(), "POST", "/worlds/delete", in, nil))
}

var errInUse = errors.New("The running server is using this. Stop the server first.")

// uses is true for what a running server has open. That's the world it opened
// when it started, and to be safe also the one that's set for the next start.
func (s State) uses(p string) bool {
	if s.Server == nil || s.off() {
		return false
	}
	top, _, _ := strings.Cut(p, "/")
	return top == s.Server.World || top == s.Server.Opened || p == "libraries" || p == "versions"
}

func (w *Web) renameFile(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Path, To string }
	if !decode(rw, r, &in) {
		return
	}
	if p, err := cleanPath(in.Path); err != nil || p == "." {
		reply(rw, nil, errors.New("That can't be renamed."))
		return
	} else if w.state(r.Context(), 0).uses(p) {
		reply(rw, nil, errInUse)
		return
	}
	log.Printf("rename %q to %q (%s)", in.Path, in.To, who(r))
	reply(rw, ok, w.call(r.Context(), "POST", "/files/rename", map[string]string{"path": in.Path, "to": in.To}, nil))
}

func (w *Web) deleteFile(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Path, Confirm string }
	if !decode(rw, r, &in) {
		return
	}
	p, err := cleanPath(in.Path)
	if err != nil || p == "." {
		reply(rw, nil, errors.New("That can't be deleted."))
		return
	}
	if w.state(r.Context(), 0).uses(p) {
		reply(rw, nil, errInUse)
		return
	}
	body := "It's gone for good, except in backups that already have it."
	var inside []FileInfo
	if w.call(r.Context(), "GET", "/files?path="+url.QueryEscape(p), nil, &inside) == nil && len(inside) > 0 {
		body = "This folder and the " + plural(len(inside), "item") + " in it are gone for good, except in backups that already have them."
	}
	if !confirmed(rw, in.Confirm, Ask{Title: "Delete " + p + "?", Action: "Delete", Danger: true, Body: body}) {
		return
	}
	log.Printf("delete %q (%s)", p, who(r))
	reply(rw, ok, w.call(r.Context(), "POST", "/files/delete", map[string]string{"path": p}, nil))
}

func (w *Web) removeMod(rw http.ResponseWriter, r *http.Request) {
	var in struct{ File, Confirm string }
	if !decode(rw, r, &in) {
		return
	}
	var mods []Mod
	if err := w.call(r.Context(), "GET", "/mods", nil, &mods); err != nil {
		reply(rw, nil, err)
		return
	}
	for _, m := range mods {
		if m.File != in.File {
			continue
		}
		if !confirmed(rw, in.Confirm, Ask{
			Title: "Remove " + m.Name + "?", Action: "Remove", Danger: true,
			Body: "This deletes " + m.File + " from the server. Blocks and items it added disappear from the world the next time those areas load. To try without it first, turn it off instead.",
		}) {
			return
		}
		log.Printf("remove mod %q (%s)", in.File, who(r))
		reply(rw, ok, w.call(r.Context(), "POST", "/mods/remove", in, nil))
		return
	}
	reply(rw, nil, errors.New("That mod isn't in the folder any more."))
}

func (w *Web) buildNow(rw http.ResponseWriter, r *http.Request) {
	s := w.state(r.Context(), 0)
	switch {
	case s.Build == "missing":
		reply(rw, nil, errors.New("The installer builder isn't set up on the server yet."))
	case s.Building:
		reply(rw, nil, errors.New("An installer is already being made."))
	default:
		log.Printf("build installer (%s)", who(r))
		go control(context.Background(), "start", w.cfg.BuildUnit)
		reply(rw, ok, nil)
	}
}

// ---- backups ----

// backupNow doesn't ask first: people keep playing while the copy is made.
func (w *Web) backupNow(rw http.ResponseWriter, r *http.Request) {
	s := w.state(r.Context(), 0)
	if s.BackingUp {
		reply(rw, nil, errors.New("A backup is already running."))
		return
	}
	log.Printf("backup (%s)", who(r))
	w.done(rw, w.begin("backup", "Making a backup", func(ctx context.Context, _ func(string)) (string, error) {
		var before, after []Backup
		if err := w.call(ctx, "GET", "/backups", nil, &before); err != nil {
			return "", err
		}
		if err := control(ctx, "start", w.cfg.BackupUnit); err != nil {
			return "", err
		}
		if err := w.call(ctx, "GET", "/backups", nil, &after); err != nil {
			return "", err
		}
		if len(after) == 0 || len(before) > 0 && !after[0].Time.After(before[0].Time) {
			return "", errors.New("the backup job ran, but no new backup turned up")
		}
		return after[0].Name, nil
	}))
}

// journal remembers a restore or a change of worlds across a crash of this
// process, so the server is never left switched off by one.
type journal struct {
	What, Name string
	WasRunning bool
}

func (w *Web) journalFile() string { return filepath.Join(w.cfg.StateDir, "restore.json") }

func (w *Web) finishInterrupted() {
	b, err := os.ReadFile(w.journalFile())
	if err != nil {
		return
	}
	var j journal
	json.Unmarshal(b, &j)
	if j.What == "worlds" {
		log.Printf("a change of worlds was interrupted, cleaning up")
		w.begin("world", "Tidying up after an interrupted change of worlds", func(ctx context.Context, _ func(string)) (string, error) {
			if j.WasRunning {
				if err := w.start(ctx); err != nil {
					return "", err
				}
			}
			os.Remove(w.journalFile())
			return "", errors.New("the dashboard restarted in the middle of a change of worlds. Check on the Worlds page which one is in use before you try once more")
		})
		return
	}
	log.Printf("a restore was interrupted, cleaning up")
	w.begin("restore", "Tidying up after an interrupted restore", func(ctx context.Context, _ func(string)) (string, error) {
		if err := w.call(ctx, "POST", "/restore/recover", struct{}{}, nil); err != nil {
			return "", err
		}
		if j.WasRunning {
			if err := w.start(ctx); err != nil {
				return "", err
			}
		}
		os.Remove(w.journalFile())
		return "", errors.New("the dashboard restarted in the middle of a restore. The server is running again, so check the world before you try once more")
	})
}

// swap is one quick change that needs the server switched off.
type swap struct {
	what, name      string // for the journal
	doing, starting string // what the page says meanwhile
	start           bool   // when it worked, start the server even if it was off
	change          func() error
}

// swapFiles stops the server, runs the change, and puts the server back the
// way it was, whether or not the change worked.
func (w *Web) swapFiles(ctx context.Context, step func(string), x swap) error {
	units, err := showUnits(ctx, w.cfg.Service)
	if err != nil {
		return err
	}
	j := journal{What: x.what, Name: x.name, WasRunning: !units[w.cfg.Service].off()}
	b, _ := json.Marshal(j)
	if err := os.WriteFile(w.journalFile(), b, 0o600); err != nil {
		return err
	}
	if j.WasRunning {
		step("Saving the world and stopping")
		if err := control(ctx, "stop", w.cfg.Service); err != nil {
			os.Remove(w.journalFile())
			return err
		}
	}
	// Someone on the machine can have started it again. Files that a running
	// server uses must stay where they are.
	if units, err = showUnits(ctx, w.cfg.Service); err == nil && !units[w.cfg.Service].off() {
		err = errors.New("the server didn't stay off, so nothing was changed")
	}
	if err == nil {
		if x.doing != "" {
			step(x.doing)
		}
		err = x.change()
	}
	if j.WasRunning || x.start && err == nil {
		if err != nil {
			x.starting = "Starting"
		}
		step(x.starting)
		if e := w.start(ctx); e != nil {
			return errors.Join(err, e)
		}
	}
	os.Remove(w.journalFile())
	return err
}

func (w *Web) restore(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Confirm, Scope string }
	if !decode(rw, r, &in) {
		return
	}
	name := in.Name
	var list []Backup
	if err := w.call(r.Context(), "GET", "/backups", nil, &list); err != nil {
		reply(rw, nil, err)
		return
	}
	var pick *Backup
	for i := range list {
		if list[i].Name == name {
			pick = &list[i]
		}
	}
	if pick == nil {
		reply(rw, nil, errors.New("That isn't one of the backups."))
		return
	}
	s := w.state(r.Context(), 0)
	if s.BackingUp {
		reply(rw, nil, errBackup)
		return
	}
	body := "Anything built or changed since then is replaced. A copy of how things are now is kept, so you can undo this."
	if on, count := s.online(); count > 0 {
		body = on + areOnline(count) + " and will be disconnected. " + body
	}
	if !confirmed(rw, in.Confirm, Ask{
		Title: "Restore " + name + "?", Body: body, Action: "Restore", Danger: true,
		Options: []AskOption{
			{"world", "World only", "Mods, settings and the whitelist stay as they are."},
			{"all", "Everything", "World, mods, settings, whitelist, bans and operators go back too."},
		},
	}) {
		return
	}
	if in.Scope != "all" && in.Scope != "world" {
		reply(rw, nil, errors.New("Pick what to restore."))
		return
	}
	log.Printf("restore %q scope=%s (%s)", name, in.Scope, who(r))
	arg := map[string]string{"name": name, "scope": in.Scope}
	w.done(rw, w.begin("restore", "Checking and unpacking the backup", func(ctx context.Context, step func(string)) (string, error) {
		if err := w.call(ctx, "POST", "/restore/prepare", arg, nil); err != nil {
			return "", err
		}
		return name, w.swapFiles(ctx, step, swap{what: "restore", name: name, doing: "Putting the files in place", starting: "Starting", change: func() error {
			return w.call(ctx, "POST", "/restore/commit", arg, nil)
		}})
	}))
}

// undoes tells what undoing a restore brings back. Since the restore, the world
// can have been set aside, or another one can be in use.
func undoes(s *AgentState) string {
	switch {
	case s == nil || s.Restore == nil:
	case s.Restore.Scope == "all":
		return "Everything goes back to how it was just before the restore. What has changed since the restore is lost, and so are worlds that were added since."
	case s.Restore.World != "" && s.Restore.World != s.World:
		return "\u201c" + s.Restore.World + "\u201d goes back to how it was just before the restore. What has changed in it since the restore is lost. The world in use stays as it is."
	}
	return "Everything goes back to how it was just before the restore. What has changed since the restore is lost."
}

func (w *Web) undo(rw http.ResponseWriter, r *http.Request) {
	var in struct{ Confirm string }
	if !decode(rw, r, &in) {
		return
	}
	s := w.state(r.Context(), 0)
	if s.BackingUp {
		reply(rw, nil, errBackup)
		return
	}
	body := undoes(s.Server)
	if on, count := s.online(); count > 0 {
		body = on + areOnline(count) + " and will be disconnected. " + body
	}
	if !confirmed(rw, in.Confirm, Ask{Title: "Undo the restore?", Body: body, Action: "Undo restore", Danger: true}) {
		return
	}
	log.Printf("undo restore (%s)", who(r))
	w.done(rw, w.begin("undo", "Undoing the restore", func(ctx context.Context, step func(string)) (string, error) {
		return "", w.swapFiles(ctx, step, swap{what: "restore", name: "undo", doing: "Putting the files in place", starting: "Starting", change: func() error {
			return w.call(ctx, "POST", "/restore/undo", struct{}{}, nil)
		}})
	}))
}
