package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Unit is what systemd says about one service.
type Unit struct {
	Load, Active, Sub, Result string
	Since                     time.Time
	Restarts                  int
}

// busy is true while a run-once service does its job.
func (u Unit) busy() bool {
	return u.Active == "activating" || u.Active == "active" && u.Sub != "exited"
}

func (u Unit) off() bool { return u.Active == "inactive" || u.Active == "failed" }

func (u Unit) up() bool { return u.Active == "active" || u.Active == "reloading" }

// showUnits asks systemd for both services at once. Reading needs no rights.
func showUnits(ctx context.Context, names ...string) (map[string]Unit, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := append([]string{"show", "--timestamp=unix", "-p",
		"Id,LoadState,ActiveState,SubState,Result,ActiveEnterTimestamp,NRestarts", "--"}, names...)
	out, err := exec.CommandContext(ctx, "systemctl", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("systemd didn't answer: %w", err)
	}
	units := map[string]Unit{}
	for _, block := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		var u Unit
		id := ""
		for _, l := range strings.Split(block, "\n") {
			k, v, _ := strings.Cut(l, "=")
			switch k {
			case "Id":
				id = v
			case "LoadState":
				u.Load = v
			case "ActiveState":
				u.Active = v
			case "SubState":
				u.Sub = v
			case "Result":
				u.Result = v
			case "NRestarts":
				u.Restarts, _ = strconv.Atoi(v)
			case "ActiveEnterTimestamp":
				if n, err := strconv.ParseInt(strings.TrimPrefix(v, "@"), 10, 64); err == nil && n > 0 {
					u.Since = time.Unix(n, 0)
				}
			}
		}
		units[id] = u
	}
	return units, nil
}

// control starts, stops or restarts a service and waits until it's done.
// The rights come from a polkit rule that names these units and nothing else.
func control(ctx context.Context, verb, unit string) error {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "systemctl", "--no-ask-password", verb, "--", unit)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Ubuntu couldn't %s it: %s", verb, lastLine(out.String()))
	}
	return nil
}

// Host is the load of the whole machine.
type Host struct {
	CPU      float64 `json:"cpu"` // 0 to 100, over all cores
	MemUsed  int64   `json:"memUsed"`
	MemTotal int64   `json:"memTotal"`
}

type cpuMeter struct{ busy, total uint64 }

func (c *cpuMeter) read() Host {
	var h Host
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		line, _, _ := strings.Cut(string(b), "\n")
		var busy, total uint64
		for i, f := range strings.Fields(line)[1:] {
			if i > 7 {
				break // guest time is already counted in user time
			}
			n, _ := strconv.ParseUint(f, 10, 64)
			total += n
			if i != 3 && i != 4 {
				busy += n
			}
		}
		if d := total - c.total; c.total > 0 && d > 0 {
			h.CPU = 100 * float64(busy-c.busy) / float64(d)
		}
		c.busy, c.total = busy, total
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		var total, avail int64
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			n, _ := strconv.ParseInt(f[1], 10, 64)
			switch f[0] {
			case "MemTotal:":
				total = n << 10
			case "MemAvailable:":
				avail = n << 10
			}
		}
		h.MemTotal, h.MemUsed = total, total-avail
	}
	return h
}
