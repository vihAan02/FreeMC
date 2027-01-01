package main

import (
	"bufio"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// LogFile is one file in logs/ or crash-reports/.
type LogFile struct {
	Name string    `json:"name"`
	Kind string    `json:"kind"` // log or crash
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

var reLogName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.(log|log\.gz|txt)$`)

func (a *Agent) logFiles() ([]LogFile, error) {
	root, err := a.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := []LogFile{}
	for _, d := range [][2]string{{"logs", "log"}, {"crash-reports", "crash"}} {
		dir, err := root.Open(d[0])
		if err != nil {
			continue
		}
		entries, _ := dir.ReadDir(2000)
		dir.Close()
		for _, e := range entries {
			fi, err := e.Info()
			if err == nil && fi.Mode().IsRegular() && reLogName.MatchString(e.Name()) {
				out = append(out, LogFile{d[0] + "/" + e.Name(), d[1], fi.Size(), fi.ModTime()})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

type logPage struct {
	Lines []Line `json:"lines"`
	Total int    `json:"total"` // how many lines matched
	Cut   bool   `json:"cut"`   // the file goes on past what was read
}

// readLog returns the newest matching lines. Old logs are gzipped, and a
// small file can unpack to a huge one, so reading stops at 200 MB.
func (a *Agent) readLog(name, find, level string, limit int) (*logPage, error) {
	dir, base, ok := strings.Cut(name, "/")
	if !ok || (dir != "logs" && dir != "crash-reports") || !reLogName.MatchString(base) {
		return nil, errors.New("that isn't one of the logs")
	}
	root, err := a.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, _, err := regular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return scanLog(f, strings.HasSuffix(name, ".gz"), find, level, limit)
}

func scanLog(f *os.File, packed bool, find, level string, limit int) (*logPage, error) {
	var in io.Reader = f
	if packed {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, errors.New("that log is damaged")
		}
		in = gz
	}
	lim := &io.LimitedReader{R: in, N: 200 << 20}
	if limit < 1 || limit > 2000 {
		limit = 1000
	}
	find = strings.ToLower(find)
	p := &logPage{Lines: []Line{}}
	r := bufio.NewReaderSize(lim, 64<<10)
	last := "" // a stack trace belongs to the line above it
	var n int64
	for {
		raw, err := r.ReadSlice('\n')
		long := errors.Is(err, bufio.ErrBufferFull)
		if len(raw) > 0 {
			n++
			text := cleanLine(strings.TrimRight(string(raw), "\r\n"))
			if m := reLine.FindStringSubmatch(text); m != nil {
				last = m[5]
			}
			keep := find == "" || strings.Contains(strings.ToLower(text), find)
			switch level {
			case "problems":
				keep = keep && (last == "WARN" || last == "ERROR" || last == "FATAL")
			case "errors":
				keep = keep && (last == "ERROR" || last == "FATAL")
			}
			if keep {
				p.Total++
				p.Lines = append(p.Lines, Line{n, text})
				if len(p.Lines) >= 2*limit {
					p.Lines = append([]Line(nil), p.Lines[len(p.Lines)-limit:]...)
				}
			}
		}
		for long {
			_, err = r.ReadSlice('\n')
			long = errors.Is(err, bufio.ErrBufferFull)
		}
		if err != nil {
			break
		}
	}
	p.Cut = lim.N <= 0
	if len(p.Lines) > limit {
		p.Lines = p.Lines[len(p.Lines)-limit:]
	}
	return p, nil
}
