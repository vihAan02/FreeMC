package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hashRounds   = 600_000
	minPassword  = 12
	sessionIdle  = 7 * 24 * time.Hour
	sessionTotal = 30 * 24 * time.Hour
)

func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, pw, salt, hashRounds, 32)
	if err != nil {
		return "", err
	}
	e := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", hashRounds, e.EncodeToString(salt), e.EncodeToString(key)), nil
}

func checkPassword(stored, pw string) bool {
	p := strings.Split(strings.TrimSpace(stored), "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	rounds, err := strconv.Atoi(p[1])
	salt, err2 := base64.RawStdEncoding.DecodeString(p[2])
	want, err3 := base64.RawStdEncoding.DecodeString(p[3])
	if err != nil || err2 != nil || err3 != nil || rounds < 1 || rounds > 10_000_000 || len(want) != 32 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, rounds, 32)
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// Auth holds the sessions. They are saved too, so that a machine that is switched
// off every night doesn't ask for the password every morning. The saved file
// holds only fingerprints, which can't be turned back into a sign-in.
type Auth struct {
	file string
	kept string

	mu       sync.Mutex
	sessions map[[32]byte]*session
	fails    map[string]*failure
	budget   float64 // wrong guesses left, over every address together
	refilled time.Time
	hashing  sync.Mutex // one password check at a time, to spare the game
}

type session struct {
	made, seen time.Time
	password   string // a fingerprint of the stored hash it was made under
	saved      time.Time
}

type failure struct {
	count int
	until time.Time
	last  time.Time
}

func newAuth(dir string) *Auth {
	a := &Auth{
		file: filepath.Join(dir, "password"), kept: filepath.Join(dir, "sessions"), sessions: map[[32]byte]*session{},
		fails: map[string]*failure{}, budget: 30, refilled: time.Now(),
	}
	b, _ := os.ReadFile(a.kept)
	for _, l := range strings.Split(string(b), "\n") {
		var id, pw string
		var made, seen int64
		if n, _ := fmt.Sscan(l, &id, &made, &seen, &pw); n != 4 {
			continue
		}
		k, err := hex.DecodeString(id)
		s := &session{made: time.Unix(made, 0), seen: time.Unix(seen, 0), password: pw}
		if err == nil && len(k) == 32 && !s.expired(time.Now()) {
			a.sessions[[32]byte(k)] = s
		}
	}
	return a
}

// save writes the sessions down. The caller holds the lock.
func (a *Auth) save() {
	var b strings.Builder
	now := time.Now()
	for k, s := range a.sessions {
		if s.saved = now; !s.expired(now) {
			fmt.Fprintf(&b, "%x %d %d %s\n", k, s.made.Unix(), s.seen.Unix(), s.password)
		}
	}
	if os.WriteFile(a.kept+".new", []byte(b.String()), 0o600) == nil {
		os.Rename(a.kept+".new", a.kept)
	}
}

func (a *Auth) stored() string {
	b, _ := os.ReadFile(a.file)
	return strings.TrimSpace(string(b))
}

type errWait struct{ d time.Duration }

func (e errWait) Error() string {
	s := int(e.d.Seconds()) + 1
	if s >= 90 {
		return fmt.Sprintf("Too many wrong passwords. Try again in %d minutes.", (s+59)/60)
	}
	return fmt.Sprintf("Too many wrong passwords. Try again in %d seconds.", s)
}

var (
	errNoPassword    = errors.New("No password is set yet. On the server, run: sudo mcdash passwd")
	errWrongPassword = errors.New("That password isn't right.")
)

// admit decides whether this address may try now. Five wrong guesses in a
// row start a wait that doubles up to 15 minutes. All addresses together get
// 30 wrong guesses, then one every 10 seconds.
func (a *Auth) admit(from string, now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.budget = min(30, a.budget+now.Sub(a.refilled).Seconds()/10)
	a.refilled = now
	if f := a.fails[from]; f != nil && now.Before(f.until) {
		return errWait{f.until.Sub(now)}
	}
	if a.budget < 1 {
		return errWait{10 * time.Second}
	}
	return nil
}

func (a *Auth) failed(from string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.budget--
	for k, f := range a.fails {
		if now.Sub(f.last) > time.Hour {
			delete(a.fails, k)
		}
	}
	f := a.fails[from]
	if f == nil {
		if len(a.fails) >= 1000 {
			return // the shared budget still holds
		}
		f = &failure{}
		a.fails[from] = f
	}
	f.count++
	f.last = now
	if f.count >= 5 {
		f.until = now.Add(min(30*time.Second<<min(f.count-5, 10), 15*time.Minute))
	}
}

func (a *Auth) login(from, pw string) (string, error) {
	a.hashing.Lock()
	defer a.hashing.Unlock()
	// Checked while holding the lock, so guesses sent all at once can't slip
	// past the limit together.
	if err := a.admit(from, time.Now()); err != nil {
		return "", err
	}
	stored := a.stored()
	if stored == "" {
		return "", errNoPassword
	}
	if len(pw) > 1024 || !checkPassword(stored, pw) {
		a.failed(from, time.Now())
		return "", errWrongPassword
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.fails, from)
	now := time.Now()
	for k, s := range a.sessions {
		if s.expired(now) {
			delete(a.sessions, k)
		}
	}
	a.sessions[sha256.Sum256([]byte(token))] = &session{made: now, seen: now, password: mark(stored)}
	a.save()
	return token, nil
}

func (s *session) expired(now time.Time) bool {
	return now.Sub(s.seen) > sessionIdle || now.Sub(s.made) > sessionTotal
}

func (a *Auth) valid(token string) bool {
	if token == "" {
		return false
	}
	stored := a.stored()
	key := sha256.Sum256([]byte(token))
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[key]
	if s == nil {
		return false
	}
	// A new password ends every session made under the old one.
	if s.expired(now) || stored == "" || s.password != mark(stored) {
		delete(a.sessions, key)
		a.save()
		return false
	}
	s.seen = now
	if now.Sub(s.saved) > time.Hour {
		a.save()
	}
	return true
}

func (a *Auth) logout(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, sha256.Sum256([]byte(token)))
	a.save()
}

func mark(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func short(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

// runPasswd sets the password. It needs root, or the dashboard's own user.
func runPasswd(cfg Config, args []string) error {
	var pw string
	if len(args) > 0 && args[0] == "--generate" {
		raw := make([]byte, 15)
		rand.Read(raw)
		pw = base64.RawURLEncoding.EncodeToString(raw)
		fmt.Printf("Your dashboard password, shown once:\n\n    %s\n\nSave it in your password manager now.\n", pw)
	} else {
		var err error
		if pw, err = askTwice(); err != nil {
			return err
		}
	}
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	if err := writePrivate(cfg.StateDir, "password", []byte(hash+"\n")); err != nil {
		return err
	}
	fmt.Println("Password set. Anyone signed in to the dashboard has been signed out.")
	return nil
}

func askTwice() (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("this needs a terminal to type the password into")
	}
	defer tty.Close()
	stty := func(arg string) {
		c := exec.Command("stty", arg)
		c.Stdin = tty
		c.Run()
	}
	read := func(label string) (string, error) {
		fmt.Fprint(tty, label)
		stty("-echo")
		defer func() { stty("echo"); fmt.Fprintln(tty) }()
		var b []byte
		one := make([]byte, 1)
		for {
			if _, err := tty.Read(one); err != nil {
				return "", err
			}
			if one[0] == '\n' || one[0] == '\r' {
				return string(b), nil
			}
			b = append(b, one[0])
		}
	}
	for {
		a, err := read(fmt.Sprintf("New dashboard password (at least %d characters): ", minPassword))
		if err != nil {
			return "", err
		}
		if len([]rune(a)) < minPassword {
			fmt.Fprintf(tty, "That's too short. A few unrelated words work well.\n")
			continue
		}
		b, err := read("Type it again: ")
		if err != nil {
			return "", err
		}
		if a == b {
			return a, nil
		}
		fmt.Fprintln(tty, "Those two didn't match, so try again.")
	}
}
