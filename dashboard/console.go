package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Longer than the chat allows, since the console takes more and the reminder
// about updates needs it.
const maxCommand = 1000

var errNoConsole = errors.New("the server's console isn't open, so the command wasn't sent")

// checkCommand accepts exactly one line of printable text. A line break
// would smuggle in a second command, and control characters mean things to a
// terminal.
func checkCommand(s string) (string, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "/")
	if s == "" {
		return "", errors.New("type a command first")
	}
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxCommand {
		return "", fmt.Errorf("commands can be up to %d characters", maxCommand)
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return "", errors.New("commands have to be one line of plain text")
		}
	}
	return s, nil
}

// sendConsole pastes one line into the server's tmux window.
//
// The text goes in through standard input and a paste buffer, never as an
// argument: tmux reads a trailing ";" in an argument as the end of a
// command. The leading Ctrl-U clears anything half-typed in that window.
func sendConsole(ctx context.Context, cfg Config, line string) error {
	line, err := checkCommand(line)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := []string{}
	if cfg.TmuxSocket != "" {
		args = append(args, "-S", cfg.TmuxSocket)
	}
	// has-session comes first because load-buffer would start a tmux server
	// of our own if none were running.
	if err := exec.CommandContext(ctx, "tmux", append(args[:len(args):len(args)], "has-session", "-t", cfg.TmuxTarget)...).Run(); err != nil {
		return errNoConsole
	}
	const buf = "mcdash"
	cmd := exec.CommandContext(ctx, "tmux", append(args[:len(args):len(args)],
		"load-buffer", "-b", buf, "-", ";",
		"paste-buffer", "-d", "-b", buf, "-t", cfg.TmuxTarget)...)
	cmd.Stdin = strings.NewReader("\x15" + line + "\n")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w (%s)", errNoConsole, strings.TrimSpace(out.String()))
	}
	return nil
}
