package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// A server that was set up from its mods folder never heard of the mods that
// only players run, nor of the owner's word on who needs the others.
// "mcdash pack-import FOLDER" takes both from a pack folder.

func runImport(cfg Config, args []string) error {
	// After the first time this server's own list is the newer one, so an
	// update of the helper leaves it alone.
	first := len(args) == 2 && args[0] == "--first"
	if first {
		args = args[1:]
	}
	if len(args) != 1 {
		return errors.New("usage: mcdash pack-import [--first] <folder with modrinth.index.json>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	said, err := newAgent(cfg).takeOver(ctx, args[0], first)
	if err == nil {
		fmt.Println(said)
	}
	return err
}

func (a *Agent) takeOver(ctx context.Context, folder string, first bool) (string, error) {
	var note ownerNote
	if err := readJSON(a.notePath(), &note); err != nil {
		return "", err
	}
	// That list may be for an older Minecraft by now, which is fine.
	skip := first && note.Imported != ""
	b, err := os.ReadFile(filepath.Join(folder, "modrinth.index.json"))
	if err != nil {
		return "", err
	}
	var list packIndex
	said := "This server has its mod list already."
	if !skip {
		if json.Unmarshal(b, &list) != nil {
			return "", errors.New("the mod list can't be read, so nothing was changed")
		}
		mc, _ := a.versions()
		// The repository always has a list, but a server can be set up without it.
		if has := list.Dependencies["minecraft"]; first && mc != "" && has != mc {
			skip, said = true, fmt.Sprintf("The mod list beside this folder is for Minecraft %s, and this server runs %s, so it was left alone.", cleanLine(has), mc)
		} else if err := list.check(mc); err != nil {
			return "", fmt.Errorf("%w; nothing was changed", err)
		}
	}
	settings, err := os.ReadFile(filepath.Join(folder, "installer.json"))
	if errors.Is(err, os.ErrNotExist) {
		settings, err = []byte("{}"), nil
	}
	if err != nil {
		return "", err
	}
	next, err := a.mergeSettings(settings)
	if err != nil {
		return "", err
	}

	if !skip {
		h := sha256.Sum256(b)
		c := change{sides: map[string]map[string]string{}, imported: hex.EncodeToString(h[:]), name: list.Name, list: list.playersOnly()}
		for _, f := range list.Files {
			c.sides[f.project()] = f.Env
		}
		s, _, err := a.writePack(ctx, c)
		if err != nil {
			return "", err
		}
		said = fmt.Sprintf("The mod list is here: %d mods, %d of them only for players.", len(s.list.Files), len(s.list.playersOnly()))
		lacks := []string{}
		for _, f := range list.Files {
			if _, here := s.inFolder(f.project()); !here && placeIn(f.Env) != forPlayers {
				lacks = append(lacks, path.Base(f.Path))
			}
		}
		if len(lacks) > 0 {
			said += " These are on the list too, but not on the server, so add them on the Mods page: " + strings.Join(lacks, ", ")
		}
	}
	return said, writeJSONFile(a.settingsPath(), next)
}

// check is as strict as the installer, since friends get what's in the list.
func (p packIndex) check(mc string) error {
	if p.FormatVersion != 1 || p.Game != "minecraft" || len(p.Files) == 0 {
		return errors.New("that isn't a list of Minecraft mods")
	}
	if len(p.Name) == 0 || len(p.Name) > 100 || cleanLine(p.Name) != p.Name {
		return errors.New("the list has no name that can be used")
	}
	if has := p.Dependencies["minecraft"]; mc != "" && has != mc {
		return fmt.Errorf("the list is for Minecraft %q, and the server runs %s", has, mc)
	}
	seen := map[string]bool{}
	for _, f := range p.Files {
		name, ok := strings.CutPrefix(f.Path, "mods/")
		id, low := f.project(), strings.ToLower(name)
		sum, err := hex.DecodeString(f.Hashes["sha512"])
		switch {
		case !ok || checkModFile(name) != nil:
			return fmt.Errorf("the list has a file at %q, and only jars in mods/ can be used", f.Path)
		case id == "" || len(f.Downloads) != 1:
			return fmt.Errorf("%s doesn't come from Modrinth", name)
		case err != nil || len(sum) != 64 || f.Hashes["sha512"] != strings.ToLower(f.Hashes["sha512"]) || f.FileSize <= 0:
			return fmt.Errorf("the list doesn't say what %s should be", name)
		case seen[id] || seen[low]:
			return fmt.Errorf("%s is in the list twice", name)
		}
		seen[id], seen[low] = true, true
		for _, side := range []string{"client", "server"} {
			if e := f.Env[side]; e != "required" && e != "optional" && e != "unsupported" {
				return fmt.Errorf("the list doesn't say who needs %s", name)
			}
		}
		if f.Env["client"] == "unsupported" && f.Env["server"] == "unsupported" {
			return fmt.Errorf("the list says nobody needs %s", name)
		}
	}
	return nil
}

// mergeSettings takes over installer.json. What the owner has set here since,
// which is the address that Play joins, stays.
func (a *Agent) mergeSettings(in []byte) (map[string]json.RawMessage, error) {
	next, now := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	var typed struct {
		ID, Updates, Home string
		Server            packServer
	}
	if json.Unmarshal(in, &next) != nil || json.Unmarshal(in, &typed) != nil || next == nil {
		return nil, errors.New("installer.json can't be read, so nothing was changed")
	}
	if typed.ID != "" && !rePackID.MatchString(typed.ID) {
		return nil, errors.New("the id in installer.json can't be used, so nothing was changed")
	}
	for _, page := range []string{typed.Updates, typed.Home} {
		if page != "" && !isPage(page) {
			return nil, errors.New("installer.json has an address that isn't https, so nothing was changed")
		}
	}
	if typed.Server.Address != "" {
		if _, err := typed.Server.check(); err != nil {
			return nil, err
		}
	}
	if err := readJSON(a.settingsPath(), &now); err != nil {
		return nil, err
	}
	if len(now) == 0 {
		return next, nil
	}
	for _, k := range []string{"id", "updates", "home"} {
		if next[k] != nil {
			now[k] = next[k]
		}
	}
	if _, _, s := a.packSettings(); s.Address == "" && typed.Server.Address != "" {
		now["server"] = next["server"]
	}
	return now, nil
}

// isPage is true for an address that can go into a link and a chat message.
func isPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" &&
		len(raw) <= 200 && !strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune("\"'<>\\`", r) })
}
