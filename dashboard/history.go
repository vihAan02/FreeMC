package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// History keeps one 8-byte sample a minute for 90 days, about 1 MB in all.
type History struct {
	mu   sync.Mutex
	file string
	all  []sample
}

type sample struct {
	At      uint32 // seconds since 1970
	Up      uint8  // 1 when players could join
	Players uint8
	CPU     uint8 // percent
	Mem     uint8 // percent
}

const keepDays = 90

func openHistory(dir string) *History {
	h := &History{file: filepath.Join(dir, "history.bin")}
	b, err := os.ReadFile(h.file)
	if err != nil {
		return h
	}
	b = b[:len(b)-len(b)%8] // a power cut can leave half a sample
	cut := uint32(time.Now().AddDate(0, 0, -keepDays).Unix())
	r := bytes.NewReader(b)
	var s sample
	prev := uint32(0)
	for binary.Read(r, binary.LittleEndian, &s) == nil {
		if s.At >= cut && s.At > prev && s.At <= uint32(time.Now().Unix()) {
			h.all = append(h.all, s)
			prev = s.At
		}
	}
	h.rewrite()
	return h
}

func (h *History) rewrite() {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, h.all)
	if os.WriteFile(h.file+".new", b.Bytes(), 0o600) == nil {
		os.Rename(h.file+".new", h.file)
	}
}

func (h *History) add(s sample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := len(h.all); n > 0 && s.At <= h.all[n-1].At {
		return // the clock went back
	}
	h.all = append(h.all, s)
	if len(h.all) > (keepDays+1)*1440 {
		h.all = append([]sample(nil), h.all[1440:]...)
		h.rewrite()
		return
	}
	f, err := os.OpenFile(h.file, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	binary.Write(f, binary.LittleEndian, s)
}

// Point is one step of a graph: averages over that step, and the most
// players seen at once. Gaps in the record are null, never zero.
type Point struct {
	At      int64    `json:"t"`
	CPU     *float64 `json:"cpu"`
	Mem     *float64 `json:"mem"`
	Players *int     `json:"players"`
	Up      *float64 `json:"up"`            // share of the step that players could join
	Off     int64    `json:"off,omitempty"` // seconds that the whole machine was off
}

type HistoryView struct {
	Step   int64    `json:"step"`
	Points []Point  `json:"points"`
	Uptime *float64 `json:"uptime"` // over the whole range, 0 to 1
	Since  int64    `json:"since"`  // the first sample ever kept
	Off    int64    `json:"off"`
	Peak   int      `json:"peak"`
}

var ranges = map[string][2]int64{ // length and step, in seconds
	"1h": {3600, 60}, "24h": {86400, 900}, "7d": {7 * 86400, 2 * 3600}, "30d": {30 * 86400, 86400}, "90d": {90 * 86400, 86400},
}

func (h *History) view(name string, now time.Time) HistoryView {
	r, ok := ranges[name]
	if !ok {
		r = ranges["24h"]
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	end := (now.Unix()/r[1] + 1) * r[1]
	start := end - r[0]
	v := HistoryView{Step: r[1], Points: make([]Point, r[0]/r[1])}
	type sum struct {
		n, up, cpu, mem float64
		players         int
	}
	sums := make([]sum, len(v.Points))
	var n, up float64
	if len(h.all) > 0 {
		v.Since = int64(h.all[0].At)
	}
	for i, s := range h.all {
		t := int64(s.At)
		// No samples for more than a few minutes means that the whole machine
		// was off. A minute or two can go missing in a restart.
		if i > 0 {
			if from := int64(h.all[i-1].At) + 60; t-from > 240 {
				for g := max(from, start); g < min(t, end); {
					b := (g - start) / r[1]
					to := min(t, end, start+(b+1)*r[1])
					v.Points[b].Off += to - g
					v.Off += to - g
					g = to
				}
			}
		}
		if t < start || t >= end {
			continue
		}
		b := &sums[(t-start)/r[1]]
		b.n++
		b.up += float64(s.Up)
		b.cpu += float64(s.CPU)
		b.mem += float64(s.Mem)
		b.players = max(b.players, int(s.Players))
		v.Peak = max(v.Peak, int(s.Players))
		n++
		up += float64(s.Up)
	}
	for i, b := range sums {
		p := &v.Points[i]
		p.At = start + int64(i)*r[1]
		// Minutes with no sample at all count against uptime once the record
		// has begun: if the whole machine was off, so was the game.
		from, to := max(p.At, v.Since), min(p.At+r[1], now.Unix())
		if v.Since > 0 && to-from >= 60 {
			due := float64(to-from) / 60
			share := min(1, b.up/max(b.n, due))
			p.Up = &share
		}
		if b.n > 0 {
			cpu, mem, pl := b.cpu/b.n, b.mem/b.n, b.players
			p.CPU, p.Mem, p.Players = &cpu, &mem, &pl
		}
	}
	if n > 0 {
		due := float64(now.Unix()-max(start, v.Since)) / 60
		u := min(1, up/max(n, due))
		v.Uptime = &u
	}
	return v
}

// record takes a sample a minute for as long as the helper runs, whether or
// not anyone has the page open.
func (w *Web) record() {
	var meter cpuMeter
	meter.read()
	for range time.Tick(time.Minute) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		s := w.look(ctx)
		cancel()
		host := meter.read()
		x := sample{At: uint32(time.Now().Unix()), CPU: uint8(min(host.CPU+.5, 100))}
		if host.MemTotal > 0 {
			x.Mem = uint8(100 * host.MemUsed / host.MemTotal)
		}
		if s.Phase == "running" {
			x.Up = 1
			x.Players = uint8(min(s.Server.Players.Count, 255))
		}
		w.history.add(x)
		w.maybeBuild(s)
	}
}

// maybeBuild makes a new installer once the mod list is newer than the last
// build, and tries a failed one again only when the list changes again.
func (w *Web) maybeBuild(s State) {
	if s.Server == nil || s.Server.Pack.IsZero() || s.Building || s.Build == "missing" {
		return
	}
	w.mu.Lock()
	tried := w.built
	w.mu.Unlock()
	if !s.Server.Pack.After(tried) {
		return
	}
	w.mu.Lock()
	w.built = s.Server.Pack
	w.mu.Unlock()
	w.saveBuilt(s.Server.Pack)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		log.Print("building a new installer")
		if err := control(ctx, "start", w.cfg.BuildUnit); err != nil {
			log.Printf("the installer build failed: %v", err)
		}
	}()
}

func (w *Web) saveBuilt(t time.Time) {
	os.WriteFile(filepath.Join(w.cfg.StateDir, "built"), []byte(t.Format(time.RFC3339Nano)), 0o600)
}

func (w *Web) loadBuilt() time.Time {
	f, err := os.Open(filepath.Join(w.cfg.StateDir, "built"))
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 100))
	t, _ := time.Parse(time.RFC3339Nano, string(b))
	return t
}
