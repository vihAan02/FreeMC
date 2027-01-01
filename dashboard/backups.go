package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Backup is one archive in the backup folder.
type Backup struct {
	Name string    `json:"name"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

var reBackup = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.(tar\.gz|tgz)$`)

func checkBackupName(name string) error {
	if !reBackup.MatchString(name) || strings.Contains(name, "..") {
		return errors.New("that isn't one of the backups")
	}
	return nil
}

func listBackups(dir string) ([]Backup, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || checkBackupName(e.Name()) != nil {
			continue
		}
		out = append(out, Backup{e.Name(), fi.Size(), fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

func openBackup(dir, name string) (*os.File, error) {
	if err := checkBackupName(name); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errors.New("that backup can't be opened")
	}
	return f, nil
}

// Restore keeps what it replaced in WorkDir/previous, so it can be undone.
type Restore struct {
	Scope  string    `json:"scope"` // all or world
	Name   string    `json:"name"`
	World  string    `json:"world,omitempty"` // the folder that was replaced, if it was only that
	When   time.Time `json:"when"`
	Undone bool      `json:"undone,omitempty"`
}

type restorer struct {
	cfg Config
}

func (r restorer) staging() string  { return filepath.Join(r.cfg.WorkDir, "staging") }
func (r restorer) previous() string { return filepath.Join(r.cfg.WorkDir, "previous") }
func (r restorer) record() string   { return filepath.Join(r.cfg.WorkDir, "last-restore.json") }

// inspect reads a whole archive before anything is touched. That proves it
// is complete, finds the server folder inside it and gives the real size.
func inspect(f io.Reader, level string) (root string, world bool, size int64, err error) {
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", false, 0, errors.New("this backup is damaged")
	}
	tr := tar.NewReader(gz)
	found := false
	worlds := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", false, 0, errors.New("this backup is damaged or was cut off")
		}
		name := path.Clean(h.Name)
		if path.IsAbs(h.Name) || name == ".." || strings.HasPrefix(name, "../") {
			return "", false, 0, errors.New("this backup has files outside the server folder, so it wasn't used")
		}
		size += h.Size + 4096
		dir, base := path.Split(name)
		dir = path.Clean(dir)
		if base == "server.properties" && (!found || strings.Count(dir, "/") < strings.Count(root, "/")) {
			root, found = dir, true
		}
		if base == "level.dat" {
			worlds[dir] = true
		}
	}
	// Reading to the end checks the checksum that closes the archive.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return "", false, 0, errors.New("this backup is damaged or was cut off")
	}
	if !found {
		return "", false, 0, errors.New("this backup doesn't hold a Minecraft server folder")
	}
	return root, worlds[path.Join(root, level)], size, nil
}

// prepare unpacks the backup beside the server while the game keeps running.
func (r restorer) prepare(ctx context.Context, name, scope, level string) error {
	f, err := openBackup(r.cfg.BackupDir, name)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.MkdirAll(r.cfg.WorkDir, 0o700); err != nil {
		return err
	}
	if err := os.RemoveAll(r.staging()); err != nil {
		return err
	}
	root, world, size, err := inspect(ctxReader{ctx, f}, level)
	if err != nil {
		return err
	}
	if scope == "world" && !world {
		return fmt.Errorf("this backup has no world called %q", level)
	}
	free := r.cfg.room()
	if need := size + 1<<30; free < need {
		return fmt.Errorf("there isn't enough free disk space: this needs about %s and %s is free", human(need), human(free))
	}
	box := filepath.Join(r.staging(), "box")
	if err := os.MkdirAll(box, 0o700); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// GNU tar runs as the minecraft user, refuses paths that climb out of the
	// folder, and leaves links for last so nothing is written through one.
	cmd := exec.CommandContext(ctx, "tar", "-xz", "--no-same-owner", "--no-same-permissions", "--delay-directory-restore", "-C", box, "-f", "-")
	cmd.Stdin = f
	if out, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(r.staging())
		return fmt.Errorf("the backup couldn't be unpacked: %s", lastLine(string(out)))
	}
	from := filepath.Join(box, filepath.FromSlash(root))
	if scope == "world" {
		from = filepath.Join(from, level)
	}
	if fi, err := os.Lstat(from); err != nil || !fi.IsDir() {
		os.RemoveAll(r.staging())
		return errors.New("the backup isn't laid out as expected, so it wasn't used")
	}
	if err := r.sameGame(from, scope); err != nil {
		os.RemoveAll(r.staging())
		return err
	}
	return os.Rename(from, filepath.Join(r.staging(), "new"))
}

// The setup script notes which Minecraft a server folder is for. Putting an
// older folder under a newer game, or the other way round, breaks it.
const versionNote = ".minecraft-version"

func (r restorer) sameGame(from, scope string) error {
	if scope == "world" {
		from = filepath.Dir(from)
	}
	then, err1 := os.ReadFile(filepath.Join(from, versionNote))
	now, err2 := os.ReadFile(filepath.Join(r.cfg.ServerDir, versionNote))
	a, b := cleanLine(strings.TrimSpace(string(then))), cleanLine(strings.TrimSpace(string(now)))
	if err1 != nil || err2 != nil || a == b {
		return nil
	}
	return fmt.Errorf("this backup is from Minecraft %s and the server now runs %s, so it can't be restored from here. Use: minecraft restore, on the server", a, b)
}

// Backups leave out what Fabric can download again, and the logs. Those move
// along from the folder being replaced.
var kept = []string{".fabric", "libraries", "versions", "logs", "crash-reports"}

func carryOver(from, to string) {
	for _, name := range kept {
		if _, err := os.Lstat(filepath.Join(to, name)); errors.Is(err, os.ErrNotExist) {
			os.Rename(filepath.Join(from, name), filepath.Join(to, name))
		}
	}
}

// settle finishes a swap of the whole folder. The settings came along with it,
// so what still waited for a restart belongs to the folder that's gone.
func (r restorer) settle(from, to string) error {
	carryOver(from, to)
	if err := os.Remove(r.cfg.pendingFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (r restorer) target(scope, level string) string {
	if scope == "world" {
		return filepath.Join(r.cfg.ServerDir, level)
	}
	return r.cfg.ServerDir
}

// commit swaps the unpacked copy in. The server has to be stopped. Both
// steps are renames on one disk, so there is no half-copied state.
func (r restorer) commit(name, scope, level string) error {
	fresh := filepath.Join(r.staging(), "new")
	if _, err := os.Lstat(fresh); err != nil {
		return errors.New("the unpacked backup is gone")
	}
	if err := r.swap(fresh, scope, level); err != nil {
		return err
	}
	os.RemoveAll(r.staging())
	x := restored(name, scope, level, time.Now())
	if _, err := os.Lstat(r.previous()); err != nil {
		x.Undone = true // nothing was there before, so there's nothing to go back to
	}
	return r.save(x)
}

func restored(name, scope, level string, when time.Time) Restore {
	x := Restore{Scope: scope, Name: name, When: when}
	if scope == "world" {
		x.World = level
	}
	return x
}

// moved keeps a restore with its world when that gets another name, so that
// undoing it doesn't replace the world that has the old name now.
func (r restorer) moved(from, to string) error {
	last := r.last()
	if last == nil || last.Scope != "world" || last.World != from && last.World != "" {
		return nil
	}
	last.World = to
	return r.save(*last)
}

func (r restorer) swap(fresh, scope, level string) error {
	target := r.target(scope, level)
	// The older "previous" copy stays until the new one is safely in place.
	aside := filepath.Join(r.cfg.WorkDir, "aside")
	if err := os.RemoveAll(aside); err != nil {
		return err
	}
	if err := r.save(Restore{Scope: scope + ":" + level, Name: "in progress", When: time.Now()}); err != nil {
		return err
	}
	// A world that was set aside or deleted leaves nothing here to replace.
	if err := os.Rename(target, aside); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the current files couldn't be moved aside: %w", err)
	}
	if err := os.Rename(fresh, target); err != nil {
		os.Rename(aside, target)
		return fmt.Errorf("the backup couldn't be put in place, so nothing changed: %w", err)
	}
	if scope == "all" {
		if err := r.settle(aside, target); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(r.previous()); err != nil {
		return err
	}
	if err := os.Rename(aside, r.previous()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// recover puts things right after a power cut or crash in the middle.
func (r restorer) recover() error {
	defer os.RemoveAll(r.staging())
	last := r.last()
	if last == nil || last.Name != "in progress" {
		return nil
	}
	scope, level, _ := strings.Cut(last.Scope, ":")
	target := r.target(scope, level)
	aside := filepath.Join(r.cfg.WorkDir, "aside")
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(aside, target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Remove(r.record())
	}
	if _, err := os.Lstat(aside); err == nil {
		// Both exist, so the swap itself finished. Keep the old copy.
		if scope == "all" {
			if err := r.settle(aside, target); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(r.previous()); err != nil {
			return err
		}
		if err := os.Rename(aside, r.previous()); err != nil {
			return err
		}
		return r.save(restored("a backup", scope, level, last.When))
	}
	return os.Remove(r.record())
}

func (r restorer) undo(level string) error {
	last := r.last()
	if last == nil || last.Undone {
		return errors.New("there's no restore to undo")
	}
	if _, err := os.Lstat(r.previous()); err != nil {
		return errors.New("the copy from before the restore is gone")
	}
	if last.World != "" {
		level = last.World
	}
	fresh := filepath.Join(r.staging(), "new")
	os.RemoveAll(r.staging())
	if err := os.MkdirAll(r.staging(), 0o700); err != nil {
		return err
	}
	if err := os.Rename(r.previous(), fresh); err != nil {
		return err
	}
	if err := r.swap(fresh, last.Scope, level); err != nil {
		os.Rename(fresh, r.previous())
		r.save(*last)
		return err
	}
	last.Undone = true
	return r.save(*last)
}

func (r restorer) save(x Restore) error {
	b, _ := json.Marshal(x)
	tmp := r.record() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.record())
}

func (r restorer) last() *Restore {
	b, err := os.ReadFile(r.record())
	if err != nil {
		return nil
	}
	var x Restore
	if json.Unmarshal(b, &x) != nil {
		return nil
	}
	return &x
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func diskSpace(dir string) (total, free int64) {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return 0, 0
	}
	return int64(s.Blocks) * int64(s.Bsize), int64(s.Bavail) * int64(s.Bsize)
}

// room is how much can still be written.
func (c Config) room() int64 {
	_, free := diskSpace(c.WorkDir)
	return free
}

func human(n int64) string {
	switch {
	case n >= 10<<30:
		return fmt.Sprintf("%d GB", n>>30)
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return cleanLine(s)
}
