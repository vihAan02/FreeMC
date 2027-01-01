package main

import (
	"bufio"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	keepLines   = 2000
	maxLineLen  = 4000
	maxScanSize = 64 << 20
)

// Line is one console line. N only ever grows, so a reader can ask for
// everything after the last one it saw.
type Line struct {
	N    int64  `json:"n"`
	Text string `json:"t"`
}

// Tailer follows logs/latest.log across server restarts and works out who is
// online, which version is running and how often the server fell behind.
type Tailer struct {
	path string

	mu       sync.Mutex
	wake     chan struct{}
	lines    []Line
	next     int64
	first    string // the first line of the current log file
	fresh    bool   // the log starts with the start of a server
	news     bool   // the two above changed, so onNewLog is due
	file     *os.File
	inode    uint64
	offset   int64
	partial  string
	ready    bool
	stopping bool
	mc       string
	loader   string
	level    string // the world that this run of the server opened
	online   map[string]time.Time
	lag      []time.Time
	lastErr  string
	onNewLog func()
	onJoin   func(name string) // only for joins that happen while watching
	onGuard  func(on bool)     // the whitelist was switched while watching

	scan *scanClock
}

func newTailer(path string) *Tailer {
	return &Tailer{path: path, next: 1, wake: make(chan struct{}), online: map[string]time.Time{}}
}

var (
	reLine    = regexp.MustCompile(`^\[(\d\d):(\d\d):(\d\d)\] \[([^\]]+)/([A-Z]+)\](?: \([^)]*\))?: (.*)$`)
	reFabric  = regexp.MustCompile(`^Loading Minecraft (\S+) with Fabric Loader (\S+)`)
	reVersion = regexp.MustCompile(`^Starting minecraft server version (.+)$`)
	reLevel   = regexp.MustCompile(`^Preparing level "(.+)"$`)
	// Said to the console, or about an operator who did it in the game.
	reGuard = regexp.MustCompile(`^(?:\[[A-Za-z0-9_]{1,16}: )?Whitelist is (?:now|already) turned (on|off)\]?$`)
	reDone  = regexp.MustCompile(`^Done \([\d.,]+m?s\)!`)
	reJoin  = regexp.MustCompile(`^([A-Za-z0-9_]{1,16}) joined the game$`)
	reLeave = regexp.MustCompile(`^([A-Za-z0-9_]{1,16}) left the game$`)
	reANSI  = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
)

// cleanLine drops colour codes and control characters and caps the length.
func cleanLine(s string) string {
	s = reANSI.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return r
		case r < 0x20, r >= 0x7f && r < 0xa0:
			return -1
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			// Text-direction marks could make a line read as something else.
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	if len(s) > maxLineLen {
		cut := maxLineLen
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + " …"
	}
	return s
}

// scanClock dates the lines of a log that was written before we opened it.
// The log only holds times of day, so days are counted from midnight
// crossings and anchored to when the file was last written.
type scanClock struct {
	day   int
	prev  int
	marks []scanMark
}

type scanMark struct {
	day, sec int
	set      func(time.Time)
}

func (c *scanClock) see(sec int) {
	// Threads log slightly out of order, so only a big step back is midnight.
	if sec < c.prev-3600 {
		c.day++
	}
	c.prev = sec
}

func (c *scanClock) finish(modified time.Time) {
	y, m, d := modified.Date()
	for _, k := range c.marks {
		k.set(time.Date(y, m, d-(c.day-k.day), 0, 0, k.sec, 0, modified.Location()))
	}
}

func (t *Tailer) parse(text string, at time.Time) {
	m := reLine.FindStringSubmatch(text)
	if m == nil {
		return
	}
	level, msg := m[5], m[6]
	if !t.fresh && startsServer(msg) {
		t.begin() // something else got into the log before it
	}
	if t.scan != nil {
		sec := atoi(m[1])*3600 + atoi(m[2])*60 + atoi(m[3])
		t.scan.see(sec)
	}
	mark := func(set func(time.Time)) {
		if t.scan != nil {
			t.scan.marks = append(t.scan.marks, scanMark{t.scan.day, t.scan.prev, set})
			return
		}
		set(at)
	}
	switch {
	case strings.HasPrefix(msg, "Loading Minecraft "):
		if v := reFabric.FindStringSubmatch(msg); v != nil {
			t.mc, t.loader = v[1], v[2]
		}
	case strings.HasPrefix(msg, "Starting minecraft server version "):
		if v := reVersion.FindStringSubmatch(msg); v != nil && t.mc == "" {
			t.mc = v[1]
		}
	case strings.HasPrefix(msg, "Preparing level "):
		if v := reLevel.FindStringSubmatch(msg); v != nil {
			t.level = v[1]
		}
	case reDone.MatchString(msg):
		t.ready, t.stopping = true, false
	case msg == "Stopping server" || msg == "Stopping the server":
		t.stopping, t.ready = true, false
		t.online = map[string]time.Time{}
	case strings.HasPrefix(msg, "Can't keep up!"):
		mark(func(when time.Time) { t.lag = append(t.lag, when) })
	case level == "ERROR" || level == "FATAL":
		t.lastErr = msg
	default:
		// Chat starts with <name>, so a player can't fake these two.
		if v := reJoin.FindStringSubmatch(msg); v != nil {
			name := v[1]
			t.online[name] = at
			if t.scan == nil && t.onJoin != nil {
				go t.onJoin(name)
			}
			mark(func(when time.Time) {
				if _, ok := t.online[name]; ok {
					t.online[name] = when
				}
			})
		} else if v := reLeave.FindStringSubmatch(msg); v != nil {
			delete(t.online, v[1])
		} else if v := reGuard.FindStringSubmatch(msg); v != nil && t.scan == nil && t.onGuard != nil {
			go t.onGuard(v[1] == "on")
		}
	}
}

func startsServer(msg string) bool {
	return strings.HasPrefix(msg, "Loading Minecraft ") || strings.HasPrefix(msg, "Starting minecraft server version ")
}

// begin forgets the run of the server before this one. At midnight the game
// starts a new log too and simply goes on, so a new file alone doesn't mean
// that the server started. One that does start logs from its main thread,
// which is gone once it runs.
func (t *Tailer) begin() {
	t.fresh, t.news = true, true
	t.ready, t.stopping, t.mc, t.loader, t.level, t.lastErr = false, false, "", "", "", ""
	t.online = map[string]time.Time{}
	t.lag = nil
}

func atoi(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}

func (t *Tailer) add(text string, at time.Time) {
	text = cleanLine(text)
	if t.first == "" && text != "" {
		t.first, t.news = text, true
		if m := reLine.FindStringSubmatch(text); m != nil && (m[4] == "main" || m[4] == "ServerMain" || startsServer(m[6])) {
			t.begin()
		}
	}
	t.parse(text, at)
	t.lines = append(t.lines, Line{t.next, text})
	t.next++
	if len(t.lines) > keepLines*2 {
		t.lines = append([]Line(nil), t.lines[len(t.lines)-keepLines:]...)
	}
}

func (t *Tailer) run() {
	for {
		t.poll()
		time.Sleep(400 * time.Millisecond)
	}
}

func (t *Tailer) poll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	fi, err := os.Stat(t.path)
	if err != nil {
		return
	}
	inode := fi.Sys().(*syscall.Stat_t).Ino
	if t.file == nil || inode != t.inode || fi.Size() < t.offset {
		t.reopen(fi, inode)
	} else if fi.Size() > t.offset {
		t.read(time.Now(), 4<<20)
	}
	if t.news {
		t.news = false
		if t.onNewLog != nil {
			go t.onNewLog()
		}
	}
}

func (t *Tailer) reopen(fi os.FileInfo, inode uint64) {
	f, err := os.Open(t.path)
	if err != nil {
		return
	}
	if t.file != nil {
		// The last lines of the old log, such as someone who just left.
		for inode != t.inode && t.read(time.Now(), 4<<20) {
		}
		t.file.Close()
	}
	t.file, t.inode, t.offset, t.partial = f, inode, 0, ""
	t.first, t.fresh = "", false
	if fi.Size() > maxScanSize {
		t.offset = fi.Size() - maxScanSize
	}
	t.scan = &scanClock{}
	for t.offset < fi.Size() {
		if !t.read(fi.ModTime(), 4<<20) {
			break
		}
	}
	t.scan.finish(fi.ModTime())
	t.scan = nil
	t.notify()
}

// read takes in at most max bytes and reports whether it got any.
func (t *Tailer) read(at time.Time, max int64) bool {
	r := bufio.NewReaderSize(io.NewSectionReader(t.file, t.offset, max), 64<<10)
	got := false
	for {
		chunk, err := r.ReadString('\n')
		if chunk != "" {
			got = true
			t.offset += int64(len(chunk))
		}
		if err != nil {
			// The rest of this line hasn't been written yet. Cap it, so that a
			// line that never ends can't fill the memory.
			if len(t.partial) < maxLineLen*4 {
				t.partial += chunk
			}
			break
		}
		t.add(strings.TrimRight(t.partial+chunk, "\r\n"), at)
		t.partial = ""
	}
	if got {
		t.notify()
	}
	return got
}

func (t *Tailer) notify() {
	close(t.wake)
	t.wake = make(chan struct{})
}

// after returns the lines with a number above n, newest last. When there are
// none it waits for up to wait.
func (t *Tailer) after(n int64, limit int, wait time.Duration, done <-chan struct{}) []Line {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		t.mu.Lock()
		i := len(t.lines)
		for i > 0 && t.lines[i-1].N > n {
			i--
		}
		out := append([]Line{}, t.lines[i:]...)
		wake := t.wake
		t.mu.Unlock()
		if len(out) > limit {
			out = out[len(out)-limit:]
		}
		if len(out) > 0 {
			return out
		}
		select {
		case <-wake:
		case <-timer.C:
			return out
		case <-done:
			return out
		}
	}
}

func (t *Tailer) last() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.next - 1
}

type logSummary struct {
	Ready, Stopping   bool
	Minecraft, Loader string
	Level             string
	Online            map[string]time.Time
	LagHour           int
	LastError         string
}

func (t *Tailer) summary() logSummary {
	t.mu.Lock()
	defer t.mu.Unlock()
	cut := time.Now().Add(-time.Hour)
	kept := t.lag[:0]
	for _, x := range t.lag {
		if x.After(cut) {
			kept = append(kept, x)
		}
	}
	t.lag = kept
	online := make(map[string]time.Time, len(t.online))
	for k, v := range t.online {
		online[k] = v
	}
	return logSummary{t.ready, t.stopping, t.mc, t.loader, t.level, online, len(kept), t.lastErr}
}
