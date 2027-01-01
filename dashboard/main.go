// mcdash is the helper that runs beside one Minecraft server and does what
// the dashboard on Vercel asks.
//
// It runs as two processes that share this one file:
//
// mcdash web: the sign-in and the controls, as the user "mcdash"
// mcdash agent: files and the console, as the user "minecraft"
//
// Neither is root, and neither is the parent of the game, so the game keeps
// running when either of them stops.
package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
)

var version = "dev"

func main() {
	log.SetFlags(0)
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "passwd" || cmd == "link" || cmd == "pack-import" {
		useEnvFile("/etc/mcdash/mcdash.env")
	}
	var err error
	switch cmd {
	case "web":
		err = runWeb(loadConfig())
	case "agent":
		err = runAgent(loadConfig())
	case "passwd":
		err = runPasswd(loadConfig(), os.Args[2:])
	case "link":
		err = runLink(loadConfig(), os.Args[2:])
	case "pack-import":
		err = runImport(loadConfig(), os.Args[2:])
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintln(os.Stderr, "usage: mcdash web | agent | passwd | link | pack-import | version")
		os.Exit(2)
	}
	if err != nil {
		log.Fatalf("mcdash %s: %v", cmd, err)
	}
}

// listen takes the socket that systemd opened for this process. systemd
// creates it with the right owner and keeps it while the process restarts,
// so nothing else can take its place. Outside systemd it makes its own.
func listen(network, path string) (net.Listener, error) {
	if pid, _ := strconv.Atoi(os.Getenv("LISTEN_PID")); pid == os.Getpid() {
		if n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS")); n != 1 {
			return nil, errors.New("expected exactly one socket from systemd")
		}
		f := os.NewFile(3, "systemd-socket")
		defer f.Close()
		return net.FileListener(f)
	}
	if network == "tcp" {
		return net.Listen(network, path)
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(path, 0o600)
}
