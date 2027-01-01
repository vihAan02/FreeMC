package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	maxText     = 2 << 20
	maxChunk    = 4 << 20   // Vercel takes at most 4.5 MB in one request
	maxUpload   = 1 << 30   // and carries 10 GB a month for free
	maxDownload = 500 << 20 // so big files are copied from the server itself
)

// FileInfo is one row of the file list.
type FileInfo struct {
	Name string    `json:"name"`
	Dir  bool      `json:"dir"`
	Link bool      `json:"link,omitempty"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

// open returns the server folder as an os.Root. Every path the page sends is
// resolved inside it by the operating system, one step at a time, so neither
// ".." nor a link planted by a mod can lead anywhere else.
func (a *Agent) open() (*os.Root, error) {
	r, err := os.OpenRoot(a.cfg.ServerDir)
	if err != nil {
		return nil, errors.New("the server's folder isn't there")
	}
	return r, nil
}

func cleanPath(p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return ".", nil
	}
	if !utf8.ValidString(p) || len(p) > 1024 || !filepath.IsLocal(p) || path.Clean(p) != p || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
		return "", errors.New("that path can't be used")
	}
	return p, nil
}

func fileError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("that isn't there any more")
	case errors.Is(err, fs.ErrExist), errors.Is(err, syscall.ENOTEMPTY):
		return errors.New("something with that name is already there")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("the server doesn't allow that")
	case strings.Contains(err.Error(), "escapes"):
		return errors.New("that leads outside the server's folder")
	}
	return err
}

func (a *Agent) listFiles(p string) ([]FileInfo, error) {
	p, err := cleanPath(p)
	if err != nil {
		return nil, err
	}
	root, err := a.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	d, err := root.Open(p)
	if err != nil {
		return nil, fileError(err)
	}
	defer d.Close()
	entries, err := d.ReadDir(5000)
	if err != nil && err != io.EOF {
		return nil, errors.New("that isn't a folder")
	}
	out := []FileInfo{}
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, FileInfo{e.Name(), fi.IsDir(), fi.Mode()&os.ModeSymlink != 0, fi.Size(), fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// regular opens a plain file for reading, and nothing else: a pipe would
// hang, and a device has no business here.
func regular(root *os.Root, p string) (*os.File, os.FileInfo, error) {
	f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, fileError(err)
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = errors.New("that isn't a file")
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

type textFile struct {
	Text string `json:"text"`
	Was  string `json:"was"` // changes when anyone else saves the file
}

func stamp(fi os.FileInfo) string {
	return strconv.FormatInt(fi.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(fi.Size(), 36)
}

func (a *Agent) readText(p string) (*textFile, error) {
	p, err := cleanPath(p)
	if err != nil {
		return nil, err
	}
	root, err := a.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, fi, err := regular(root, p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi.Size() > maxText {
		return nil, errors.New("this file is too big to edit here; download it instead")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxText+1))
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return nil, errors.New("this isn't a text file; download it instead")
	}
	return &textFile{string(b), stamp(fi)}, nil
}

// saveText writes beside the file and renames over it, so the game never
// reads half a file.
func (a *Agent) saveText(p, text, was string) (*textFile, error) {
	p, err := cleanPath(p)
	if err != nil || p == "." {
		return nil, errors.New("that path can't be used")
	}
	if len(text) > maxText {
		return nil, errors.New("that's too long to save here")
	}
	root, err := a.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	mode := os.FileMode(0o644)
	before := a.props()
	if fi, err := root.Lstat(p); err == nil {
		if !fi.Mode().IsRegular() {
			return nil, errors.New("that isn't a file")
		}
		if was != stamp(fi) {
			return nil, errors.New("this file changed since you opened it. Open it again so you don't overwrite the newer version")
		}
		mode = fi.Mode().Perm()
	} else if was != "" {
		return nil, fileError(err)
	}
	tmp := path.Join(path.Dir(p), ".mcdash-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return nil, fileError(err)
	}
	_, err = f.WriteString(text)
	if err2 := f.Close(); err == nil {
		err = err2
	}
	if err == nil {
		err = root.Rename(tmp, p)
	}
	if err != nil {
		root.Remove(tmp)
		return nil, fileError(err)
	}
	fi, err := root.Lstat(p)
	if err != nil {
		return nil, fileError(err)
	}
	if p == propName {
		if err := a.edited(before); err != nil {
			return nil, err
		}
	}
	return &textFile{Was: stamp(fi)}, nil
}

const propName = "server.properties"

func (a *Agent) fileStep(step, p, to string) error {
	p, err := cleanPath(p)
	if err != nil {
		return err
	}
	if p == "." {
		return errors.New("that's the server's own folder")
	}
	root, err := a.open()
	if err != nil {
		return err
	}
	defer root.Close()
	switch step {
	case "mkdir":
		return fileError(root.Mkdir(p, 0o755))
	case "delete":
		if err := root.RemoveAll(p); err != nil || p != propName {
			return fileError(err)
		}
		return a.edited(nil)
	case "rename":
		if to, err = cleanPath(to); err != nil || to == "." {
			return errors.New("that name can't be used")
		}
		if _, err := root.Lstat(to); err == nil {
			return errors.New("something with that name is already there")
		}
		if err := root.Rename(p, to); err != nil || p != propName && to != propName {
			return fileError(err)
		}
		return a.edited(nil)
	}
	return errors.New("unknown step")
}

// ---- uploads arrive in pieces ----

var reUpload = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

func (a *Agent) uploadPath(id string) (string, error) {
	if !reUpload.MatchString(id) {
		return "", errors.New("that upload can't be found")
	}
	return filepath.Join(a.cfg.WorkDir, "upload-"+id), nil
}

func (a *Agent) piece(id string, offset int64, body io.Reader) error {
	file, err := a.uploadPath(id)
	if err != nil {
		return err
	}
	if offset < 0 || offset > maxUpload {
		return fmt.Errorf("files can be up to %s here", human(maxUpload))
	}
	if a.cfg.room() < 2<<30 {
		return errors.New("the server's disk is nearly full, so the upload was stopped")
	}
	if offset == 0 {
		a.sweep()
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || fi.Size() < offset {
		return errors.New("part of the upload went missing, so start it again")
	}
	if err := f.Truncate(offset); err != nil {
		return err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(body, maxChunk+1))
	if err != nil {
		return errors.New("the upload was cut off")
	}
	if n > maxChunk || offset+n > maxUpload {
		os.Remove(file)
		return fmt.Errorf("files can be up to %s here", human(maxUpload))
	}
	return nil
}

// sweep clears uploads that were never finished.
func (a *Agent) sweep() {
	old, _ := filepath.Glob(filepath.Join(a.cfg.WorkDir, "upload-*"))
	for _, f := range old {
		if fi, err := os.Lstat(f); err == nil && time.Since(fi.ModTime()) > 2*time.Hour {
			os.Remove(f)
		}
	}
}

func (a *Agent) putFile(id, p string, replace bool) error {
	src, err := a.uploadPath(id)
	if err != nil {
		return err
	}
	asks := false // then it stays, so saying yes doesn't mean sending it again
	defer func() {
		if !asks {
			os.Remove(src)
		}
	}()
	p, err = cleanPath(p)
	if err != nil || p == "." {
		return errors.New("that name can't be used")
	}
	root, err := a.open()
	if err != nil {
		return err
	}
	defer root.Close()
	if fi, err := root.Lstat(p); err == nil && (!replace || !fi.Mode().IsRegular()) {
		asks = !replace
		return errors.New("something with that name is already there")
	}
	in, err := os.Open(src)
	if err != nil {
		return errors.New("that upload can't be found")
	}
	defer in.Close()
	tmp := path.Join(path.Dir(p), ".mcdash-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	out, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fileError(err)
	}
	_, err = io.Copy(out, in)
	if err2 := out.Close(); err == nil {
		err = err2
	}
	if err == nil {
		err = root.Rename(tmp, p)
	}
	if err != nil {
		root.Remove(tmp)
		return fileError(err)
	}
	if p == propName {
		return a.edited(nil)
	}
	return nil
}

func (a *Agent) download(w http.ResponseWriter, r *http.Request, f *os.File, fi os.FileInfo) {
	if fi.Size() > maxDownload {
		reply(w, nil, fmt.Errorf("this is %s, which is too big to send through Vercel. Copy it from the server's own folder instead", human(fi.Size())))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("ETag", `"`+stamp(fi)+`"`)
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// ---- worlds ----

// World is one folder that holds a level.dat.
type World struct {
	Name   string    `json:"name"`
	Active bool      `json:"active"`
	Size   int64     `json:"size"`
	Played time.Time `json:"played"`
}

const maxWorld = 61

var (
	reWorld    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,60}$`)
	reNotWorld = regexp.MustCompile(`[^A-Za-z0-9 _.-]`)
)

func checkWorld(name string) error {
	if !reWorld.MatchString(name) || strings.HasSuffix(name, ".") {
		return errors.New("world names use letters, numbers, spaces, dashes and underscores")
	}
	switch strings.ToLower(name) {
	case "mods", "config", "logs", "libraries", "versions", "crash-reports", "world backups":
		return errors.New("the server already uses a folder with that name")
	}
	return nil
}

func (a *Agent) worlds() ([]World, error) {
	root, err := a.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	active := a.level()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	out := []World{}
	seen := false
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		fi, err := root.Lstat(e.Name() + "/level.dat")
		if err != nil {
			continue
		}
		w := World{Name: e.Name(), Active: e.Name() == active, Played: fi.ModTime()}
		w.Size = a.size(filepath.Join(a.cfg.ServerDir, e.Name()))
		seen = seen || w.Active
		out = append(out, w)
	}
	if !seen {
		out = append(out, World{Name: active, Active: true})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].Played.After(out[j].Played)
	})
	return out, nil
}

// noWorld is true when there's nothing yet for the server to open. A folder
// that can't be looked into, such as a link to another disk, may well hold a
// world, so that isn't called none.
func (a *Agent) noWorld(name string) bool {
	dir := filepath.Join(a.cfg.ServerDir, name)
	if _, err := os.Stat(filepath.Join(dir, "level.dat")); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	fi, err := os.Lstat(dir)
	if err == nil && fi.Mode()&os.ModeSymlink != 0 {
		_, err = os.Stat(dir)
		return err == nil
	}
	return true
}

// renewal is a world that's about to be made again, and the name under which
// the old one stays.
type renewal struct {
	Name string `json:"name"`
	To   string `json:"to"`
}

func (a *Agent) renewal(now time.Time) (renewal, error) {
	root, err := a.open()
	if err != nil {
		return renewal{}, err
	}
	defer root.Close()
	name := a.level()
	if err := renewable(root, name); err != nil {
		return renewal{}, err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return renewal{}, err
	}
	taken := map[string]bool{}
	for _, e := range entries {
		taken[strings.ToLower(e.Name())] = true
	}
	return renewal{name, asideName(name, now, taken)}, nil
}

func renewable(root *os.Root, name string) error {
	fi, err := root.Lstat(name)
	if err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("this world's folder is only a link to another place, so it can't be made again from here. Make a new world instead")
	}
	if err == nil {
		_, err = root.Lstat(name + "/level.dat")
	}
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("there's no world to make again. The server makes one when it starts")
	}
	return fileError(err)
}

// asideName dates a world's name. The name in server.properties can be
// anything, but this one has to pass checkWorld to be of use later.
func asideName(name string, now time.Time, taken map[string]bool) string {
	name = strings.TrimLeft(reNotWorld.ReplaceAllString(name, "_"), " _.-")
	if name == "" {
		name = "world"
	}
	for n := 1; ; n++ {
		end := " before " + now.Format("2006-01-02")
		if n > 1 {
			end += " " + strconv.Itoa(n)
		}
		to := strings.TrimRight(name[:min(len(name), maxWorld-len(end))], " ") + end
		if !taken[strings.ToLower(to)] {
			return to
		}
	}
}

// renew gives the world in use another name and sets the seed of the one that
// the next start makes in its place. The server has to be stopped. When any
// of it fails, everything is as it was.
func (a *Agent) renew(x renewal, seed string) error {
	if err := checkWorld(x.To); err != nil {
		return err
	}
	if a.level() != x.Name {
		return errors.New("the server uses another world now, so nothing was changed")
	}
	root, err := a.open()
	if err != nil {
		return err
	}
	defer root.Close()
	if err := renewable(root, x.Name); err != nil {
		return err
	}
	if _, err := root.Lstat(x.To); err == nil {
		return errors.New("something with that name is already there")
	}
	if err := root.Rename(x.Name, x.To); err != nil {
		return fmt.Errorf("the old world couldn't be set aside, so nothing was changed: %w", fileError(err))
	}
	changes := map[string]string{"level-seed": seed}
	if checkWorld(x.Name) == nil {
		// Another world that was chosen on the Properties page, and still
		// waits for a restart, would be opened instead of the new one.
		changes["level-name"] = x.Name
	}
	err = a.rest.moved(x.Name, x.To)
	if err == nil {
		err = a.changeProps(changes, false)
	}
	if err != nil {
		if e := root.Rename(x.To, x.Name); e != nil {
			return errors.Join(err, e)
		}
		a.rest.moved(x.To, x.Name)
		return err
	}
	a.mu.Lock()
	from, to := filepath.Join(a.cfg.ServerDir, x.Name), filepath.Join(a.cfg.ServerDir, x.To)
	if s := a.sizes[from]; s != nil {
		a.sizes[to] = &sizeNote{n: s.n, at: s.at}
		delete(a.sizes, from)
	}
	a.mu.Unlock()
	return nil
}

// importWorld unpacks an uploaded zip. The world may sit at the top of the
// zip or one or more folders down.
func (a *Agent) importWorld(ctx context.Context, id, name string) error {
	src, err := a.uploadPath(id)
	if err != nil {
		return err
	}
	// With only the name to change, the upload stays for the next try.
	if err := checkWorld(name); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(a.cfg.ServerDir, name)); err == nil {
		return errors.New("there's already a folder with that name")
	}
	defer os.Remove(src)
	z, err := zip.OpenReader(src)
	if err != nil {
		return errors.New("that isn't a .zip file")
	}
	defer z.Close()
	base, found := "", false
	var total uint64
	for _, f := range z.File {
		total += f.UncompressedSize64
		if d, b := path.Split(f.Name); b == "level.dat" && (!found || len(d) < len(base)) {
			base, found = d, true
		}
	}
	if !found {
		return errors.New("there's no level.dat in that zip, so it isn't a world")
	}
	if len(z.File) > 200_000 {
		return errors.New("that zip holds too many files")
	}
	if total > uint64(max(a.cfg.room()-2<<30, 0)) {
		return errors.New("there isn't enough free disk space for that world")
	}
	box, err := os.MkdirTemp(a.cfg.WorkDir, "world-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(box)
	root, err := os.OpenRoot(box)
	if err != nil {
		return err
	}
	defer root.Close()
	left := int64(total)
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, ok := strings.CutPrefix(f.Name, base)
		if !ok || rel == "" || strings.HasSuffix(rel, "/") {
			continue
		}
		if safe, err := cleanPath(rel); err != nil || safe != rel {
			return errors.New("that zip has a file with an unsafe name, so nothing was added")
		}
		if !f.Mode().IsRegular() {
			return errors.New("that zip has a link in it, so nothing was added")
		}
		if err := root.MkdirAll(path.Dir(rel), 0o755); err != nil {
			return fileError(err)
		}
		in, err := f.Open()
		if err != nil {
			return errors.New("that zip is damaged")
		}
		out, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			in.Close()
			return fileError(err)
		}
		// The size a zip claims can be a lie, so count what comes out.
		n, err := io.Copy(out, io.LimitReader(in, left+1))
		in.Close()
		if err2 := out.Close(); err == nil {
			err = err2
		}
		if left -= n; err != nil || left < 0 {
			return errors.New("that zip is damaged")
		}
	}
	os.Remove(filepath.Join(box, "session.lock"))
	if err := os.Chmod(box, 0o755); err != nil {
		return err
	}
	return os.Rename(box, filepath.Join(a.cfg.ServerDir, name))
}

// exportWorld streams a world as a zip without a temporary copy on disk.
func (a *Agent) exportWorld(w http.ResponseWriter, r *http.Request, name string) {
	if err := checkWorld(name); err != nil {
		reply(w, nil, err)
		return
	}
	dir := filepath.Join(a.cfg.ServerDir, name)
	root, err := os.OpenRoot(dir)
	if err != nil {
		reply(w, nil, errors.New("that world isn't there"))
		return
	}
	defer root.Close()
	if n := folderSize(dir); n > 2*maxDownload {
		reply(w, nil, fmt.Errorf("this world is %s, which is too big to send through Vercel. Copy it from the server's own folder instead", human(n)))
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	z := zip.NewWriter(w)
	fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() == "session.lock" {
			return nil
		}
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		f, fi, err := regular(root, p)
		if err != nil {
			return nil
		}
		defer f.Close()
		h, _ := zip.FileInfoHeader(fi)
		h.Name = name + "/" + p
		h.Method = zip.Deflate
		if strings.HasSuffix(p, ".mca") {
			h.Method = zip.Store // already packed
		}
		out, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return err
	})
	z.Close()
}

func folderSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

type sizeNote struct {
	n    int64
	at   time.Time
	busy bool
}

// size answers with the last known size at once and counts again in the
// background when that is over 10 minutes old. A small folder is quick to
// count and may be a world that's only just being made, so that goes sooner.
func (a *Agent) size(dir string) int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sizes[dir]
	if s == nil {
		s = &sizeNote{}
		a.sizes[dir] = s
	}
	if age := time.Since(s.at); !s.busy && (age > 10*time.Minute || s.n < 10<<20 && age > 10*time.Second) {
		s.busy = true
		go func() {
			n := folderSize(dir)
			a.mu.Lock()
			s.n, s.at, s.busy = n, time.Now(), false
			a.mu.Unlock()
		}()
	}
	return s.n
}
