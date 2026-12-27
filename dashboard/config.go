package main

import (
	"os"
	"path/filepath"
	"strings"
)

// Config comes from environment variables, which systemd reads from
// /etc/mcdash/mcdash.env. Nothing secret belongs in it: the password lives,
// hashed, in the state folder that only the web process can open.
type Config struct {
	Listen     string // where the page on Vercel reaches this helper
	StateDir   string // password hash, keys and history, web process only
	AgentSock  string
	Service    string // the systemd unit that runs Minecraft
	BackupUnit string // makes one backup on demand, then exits
	NightUnit  string // the nightly one, watched so the two don't collide
	BuildUnit  string // the systemd unit that builds the players' installer
	PackDir    string // where the installer's mod list goes
	PackRepo   string // the repository on GitHub that friends' installers come from, or empty
	OutDir     string // where finished installers appear
	BuildLog   string // what the last build said
	Versions   string // names the installed Minecraft and Fabric versions
	ServerDir  string
	BackupDir  string
	WorkDir    string // same disk as ServerDir, so a restore is two renames
	Place      string // "google", so the page can say where to look, or empty
	TmuxSocket string // full path, or empty for tmux's default
	TmuxTarget string
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// useEnvFile lets "sudo mcdash passwd" see the same settings as the services.
func useEnvFile(file string) {
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if ok && strings.HasPrefix(k, "MCDASH_") && os.Getenv(k) == "" {
			os.Setenv(k, strings.Trim(v, `"`))
		}
	}
}

func loadConfig() Config {
	c := Config{
		Listen:     env("MCDASH_LISTEN", "0.0.0.0:8443"),
		StateDir:   env("MCDASH_STATE", "/var/lib/mcdash"),
		AgentSock:  env("MCDASH_AGENT_SOCK", "/run/mcdash/agent.sock"),
		Service:    env("MCDASH_SERVICE", "minecraft.service"),
		BackupUnit: env("MCDASH_BACKUP_UNIT", "mcdash-backup.service"),
		NightUnit:  env("MCDASH_NIGHTLY_UNIT", "mc-backup.service"),
		BuildUnit:  env("MCDASH_BUILD_UNIT", "mcdash-installer.service"),
		PackDir:    filepath.Clean(env("MCDASH_PACK_DIR", "/opt/minecraft/pack")),
		OutDir:     filepath.Clean(env("MCDASH_INSTALLER_DIR", "/var/lib/mcdash-installer/dist")),
		BuildLog:   env("MCDASH_BUILD_LOG", "/var/log/mcdash-installer.log"),
		Versions:   env("MCDASH_VERSIONS", "/etc/minecraft/server.conf"),
		ServerDir:  filepath.Clean(env("MCDASH_SERVER_DIR", "/opt/minecraft/server")),
		BackupDir:  filepath.Clean(env("MCDASH_BACKUP_DIR", "/opt/backups")),
		Place:      env("MCDASH_PLACE", ""),
		TmuxSocket: env("MCDASH_TMUX_SOCKET", "/run/minecraft/tmux.sock"),
		TmuxTarget: env("MCDASH_TMUX_TARGET", "=minecraft:=server"),
	}
	c.PackRepo = env("MCDASH_PACK_REPO", "")
	c.WorkDir = filepath.Clean(env("MCDASH_WORK_DIR", filepath.Join(filepath.Dir(c.ServerDir), ".mcdash")))
	return c
}
