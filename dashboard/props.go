package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Prop is one line of server.properties.
type Prop struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
	Set    bool   `json:"set,omitempty"` // a secret that has a value
}

var (
	rePropKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,80}$`)
	reSecret  = regexp.MustCompile(`password|secret|token`)
)

// unescape and escape follow Java's own rules for .properties files, which
// is what Minecraft reads and writes.
func unescape(s string) string {
	var out []uint16
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		if r[i] != '\\' || i+1 == len(r) {
			out = utf16.AppendRune(out, r[i])
			continue
		}
		i++
		switch r[i] {
		case 't':
			out = append(out, '\t')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 'f':
			out = append(out, '\f')
		case 'u':
			if i+4 < len(r) {
				if n, err := strconv.ParseUint(string(r[i+1:i+5]), 16, 16); err == nil {
					out = append(out, uint16(n))
					i += 4
					continue
				}
			}
			out = append(out, 'u')
		default:
			out = utf16.AppendRune(out, r[i])
		}
	}
	return string(utf16.Decode(out))
}

func escape(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '\\', r == '=', r == ':', r == '#', r == '!':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == ' ' && i == 0:
			b.WriteString(`\ `)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r < 0x20 || r > 0x7e:
			for _, u := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%04X`, u)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitProp(line string) (key, value string, ok bool) {
	t := strings.TrimLeft(line, " \t")
	if t == "" || t[0] == '#' || t[0] == '!' {
		return "", "", false
	}
	esc := false
	for i := 0; i < len(t); i++ {
		if esc {
			esc = false
			continue
		}
		if t[i] == '\\' {
			esc = true
		} else if t[i] == '=' || t[i] == ':' {
			return unescape(strings.TrimRight(t[:i], " \t")), unescape(strings.TrimLeft(t[i+1:], " \t")), true
		}
	}
	return unescape(t), "", true
}

func (a *Agent) propFile() string { return filepath.Join(a.cfg.ServerDir, "server.properties") }

func (a *Agent) propList() []Prop {
	out := []Prop{}
	f, err := os.Open(a.propFile())
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 1<<20))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if k, v, ok := splitProp(sc.Text()); ok {
			out = append(out, Prop{Key: k, Value: v})
		}
	}
	return out
}

func (a *Agent) props() map[string]string {
	m := map[string]string{}
	for _, p := range a.propList() {
		m[p.Key] = p.Value
	}
	return m
}

// shownProps never sends a password back to the page, only whether it's set.
func (a *Agent) shownProps() []Prop {
	list := a.propList()
	for i := range list {
		if reSecret.MatchString(list[i].Key) {
			list[i].Secret, list[i].Set, list[i].Value = true, list[i].Value != "", ""
		}
	}
	return list
}

// setProps changes only the lines it was asked to and leaves the rest of the
// file, comments included, as it was.
func (a *Agent) setProps(changes map[string]string) error {
	if len(changes) == 0 {
		return errors.New("nothing to save")
	}
	for k, v := range changes {
		if !rePropKey.MatchString(k) {
			return fmt.Errorf("%q can't be a property name", k)
		}
		if len(v) > 4000 || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
			return fmt.Errorf("%s can't hold that value", k)
		}
	}
	if l, ok := changes["level-name"]; ok {
		if err := checkWorld(l); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(a.propFile())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	left := map[string]string{}
	for k, v := range changes {
		left[k] = v
	}
	var out []string
	if len(b) > 0 {
		for _, l := range strings.Split(strings.TrimRight(string(b), "\r\n"), "\n") {
			l = strings.TrimRight(l, "\r")
			if k, _, ok := splitProp(l); ok {
				if v, ok := changes[k]; ok {
					if _, first := left[k]; !first {
						continue // a repeated line would win over the new one
					}
					l = k + "=" + escape(v)
					delete(left, k)
				}
			}
			out = append(out, l)
		}
	}
	for k, v := range left {
		out = append(out, k+"="+escape(v))
	}
	tmp := a.propFile() + ".mcdash"
	if err := os.WriteFile(tmp, []byte(strings.Join(out, "\n")+"\n"), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, a.propFile())
}

// A running server rewrites server.properties from memory now and then, for
// instance when the whitelist is switched. So changes made while it runs are
// also kept here and written again just before the next start.
func (a *Agent) pendingFile() string { return a.cfg.pendingFile() }

func (c Config) pendingFile() string { return filepath.Join(c.WorkDir, "pending.json") }

func (a *Agent) pending() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(a.pendingFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (a *Agent) savePending(m map[string]string) error {
	if len(m) == 0 {
		os.Remove(a.pendingFile())
		return nil
	}
	b, _ := json.Marshal(m)
	return os.WriteFile(a.pendingFile(), b, 0o600)
}

func (a *Agent) changeProps(changes map[string]string, running bool) error {
	if err := a.setProps(changes); err != nil {
		return err
	}
	m := a.pending()
	for k, v := range changes {
		if running {
			m[k] = v
		} else {
			delete(m, k) // or the next start would put the older value back
		}
	}
	return a.savePending(m)
}

// edited follows a change that was made to server.properties itself, on the
// Files page. What it says about a setting is newer than a value that still
// waits, so that one mustn't come back at the next start. was is nil when the
// whole file was replaced or taken away: then all of it is newer.
func (a *Agent) edited(was map[string]string) error {
	m, now := a.pending(), a.props()
	for k := range m {
		v, there := now[k]
		if old, had := was[k]; was != nil && had == there && old == v {
			continue
		}
		if there {
			m[k] = v
		} else {
			delete(m, k)
		}
	}
	return a.savePending(m)
}

func (a *Agent) applyPending() error {
	m := a.pending()
	if len(m) == 0 {
		return nil
	}
	if err := a.setProps(m); err != nil {
		return err
	}
	return a.savePending(nil)
}
