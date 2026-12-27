package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// What friends get: the address that Play joins, the newest installer on
// GitHub, and a word in the game when their pack is older than that.

// packServer is the part of pack/installer.json that is set from here. The
// rest of the file belongs to the installer and stays as it is.
type packServer struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

var (
	reAddress = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?(:[1-9][0-9]{0,4})?$`)
	rePackID  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
)

func (a *Agent) settingsPath() string { return filepath.Join(a.cfg.PackDir, "installer.json") }

func (a *Agent) packSettings() (id, home string, s packServer) {
	var in struct {
		ID     string     `json:"id"`
		Home   string     `json:"home"`
		Server packServer `json:"server"`
	}
	if b, err := os.ReadFile(a.settingsPath()); err == nil {
		json.Unmarshal(b, &in)
	}
	if !rePackID.MatchString(in.ID) {
		in.ID = "my-server"
	}
	if in.Home = strings.TrimRight(in.Home, "/"); !isPage(in.Home) {
		in.Home = ""
		if a.cfg.PackRepo != "" {
			in.Home = "https://github.com/" + a.cfg.PackRepo + "/releases/latest"
		}
	}
	return in.ID, in.Home, in.Server
}

func (s packServer) check() (packServer, error) {
	s.Name, s.Address = strings.TrimSpace(s.Name), strings.TrimSpace(s.Address)
	port := 0
	if _, p, ok := strings.Cut(s.Address, ":"); ok {
		fmt.Sscan(p, &port)
	}
	if !reAddress.MatchString(s.Address) || port > 65535 {
		return s, errors.New("that address can't be used; it looks like 203.0.113.5 or play.example.com, with :port only if it isn't 25565")
	}
	// The installer has the same rule, and a name that it refuses would stop
	// every update.
	if s.Name == "" || len([]rune(s.Name)) > 60 || len(s.Name) > 100 || strings.ContainsFunc(s.Name, func(r rune) bool { return !unicode.IsPrint(r) || r > 0xffff }) {
		return s, errors.New("that name can't be used; it can be up to 60 ordinary letters, and fewer in some alphabets")
	}
	return s, nil
}

func (a *Agent) setPackServer(s packServer) error {
	s, err := s.check()
	if err != nil {
		return err
	}
	all := map[string]json.RawMessage{}
	if err := readJSON(a.settingsPath(), &all); err != nil {
		return err
	}
	if all == nil { // the file says "null"
		all = map[string]json.RawMessage{}
	}
	if all["id"] == nil {
		all["id"] = json.RawMessage(`"my-server"`)
	}
	all["server"], _ = json.Marshal(s)
	return writeJSONFile(a.settingsPath(), all)
}

// PackFiles is what the function on Vercel asks for before it publishes. It
// checks every mod in it with Modrinth again, since this process runs beside
// the mods and can't vouch for itself.
type PackFiles struct {
	Index  packIndex  `json:"index"`
	Server packServer `json:"server"`
	Had    []string   `json:"had"` // see ownerNote
}

func (a *Agent) packFiles(ctx context.Context) (PackFiles, error) {
	s, _, err := a.writePack(ctx, change{})
	if err != nil {
		return PackFiles{}, err
	}
	_, _, server := a.packSettings()
	return PackFiles{s.list, server, append([]string{}, s.note.Had...)}, nil
}

// packPage is where friends get the installer, and the file there that names
// the newest version. Only the chat message uses these. A bad mod can change
// them here, but it can write in the chat anyway. The dashboard takes its
// links from GitHub, see web/api/publish.js. Both are empty until there is
// such a page.
func (a *Agent) packPage() (page, latest string) {
	_, page, _ = a.packSettings()
	if page == "" {
		return "", ""
	}
	if strings.HasPrefix(page, "https://github.com/") {
		return page, page + "/download/latest.json"
	}
	return page, page + "/latest.json"
}

// release remembers the newest version of the pack that friends can get.
type release struct {
	asking sync.Mutex // held while GitHub is asked, which can take a while
	asked  time.Time

	mu      sync.Mutex
	Version string
	BuiltAt time.Time
}

func (r *release) known() (string, time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Version, r.BuiltAt
}

var releaseHTTP = &http.Client{Timeout: 6 * time.Second}

// newest asks GitHub, unless it did within the last while. When GitHub can't
// be reached, what was known before still counts.
func (a *Agent) newest(ctx context.Context, within time.Duration) (now string, changed bool) {
	r := &a.release
	r.asking.Lock()
	defer r.asking.Unlock()
	was, _ := r.known()
	if time.Since(r.asked) < within {
		return was, false
	}
	r.asked = time.Now()
	_, latest := a.packPage()
	if latest == "" {
		return was, false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", latest, nil)
	if err != nil {
		return was, false
	}
	req.Header.Set("User-Agent", "mcdash/"+version)
	res, err := releaseHTTP.Do(req)
	if err != nil {
		return was, false
	}
	defer res.Body.Close()
	var got struct {
		Version string    `json:"version"`
		BuiltAt time.Time `json:"builtAt"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&got) != nil || !reGameVersion.MatchString(got.Version) {
		return was, false
	}
	r.mu.Lock()
	r.Version, r.BuiltAt = got.Version, got.BuiltAt
	r.mu.Unlock()
	return got.Version, was != "" && was != got.Version
}

// reminder is the line that a player sees. Every pack knows one translation,
// named after its own version (see ReminderMod in the installer). A game with
// the newest pack finds it and says that all is well. Any other game shows
// the fallback. So the server learns nothing about the player's mods, and
// needs no mod of its own for this.
func reminder(id, name, version, page, to string) string {
	text, _ := json.Marshal(map[string]any{
		"translate":   "modpack." + id + "." + version,
		"fallback":    "Your " + name + " modpack is out of date. Close Minecraft, open the installer you saved and press Update.",
		"color":       "yellow",
		"click_event": map[string]string{"action": "open_url", "url": page},
	})
	return "tellraw " + to + " " + string(text)
}

func (a *Agent) remind(to string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	newest, to := a.whomToRemind(ctx, to)
	if newest == "" {
		return // nothing is published yet
	}
	id, page, server := a.packSettings()
	if server.Name == "" {
		server.Name = id
	}
	if err := sendConsole(ctx, a.cfg, reminder(id, server.Name, newest, page, to)); err != nil {
		log.Printf("couldn't remind %s: %v", to, err)
	}
}

// whomToRemind asks again first, because someone who updated a moment ago has
// a version that is newer than what was known here. When that turns up a new
// one, watchReleases won't see it as new any more, so everyone is told now.
func (a *Agent) whomToRemind(ctx context.Context, to string) (newest, all string) {
	newest, changed := a.newest(ctx, 30*time.Second)
	if changed {
		log.Printf("version %s of the pack is out", newest)
		to = "@a"
	}
	return newest, to
}

// joined runs for every player who joins while the agent watches.
func (a *Agent) joined(name string) {
	time.Sleep(4 * time.Second) // so it isn't lost among the messages at the start
	if _, on := a.tail.summary().Online[name]; on {
		a.remind(name)
	}
}

// watchReleases tells the players who are online when a new version is out.
func (a *Agent) watchReleases() {
	for ; ; time.Sleep(5 * time.Minute) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		newest, changed := a.newest(ctx, time.Minute)
		cancel()
		if !changed {
			continue
		}
		log.Printf("version %s of the pack is out", newest)
		if len(a.tail.summary().Online) > 0 {
			a.remind("@a")
		}
	}
}
