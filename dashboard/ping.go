package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// Ping is the answer to the same question the multiplayer screen asks. The
// server doesn't log it, so asking every few seconds costs nothing to read.
type Ping struct {
	Online  int
	Max     int
	Names   []string
	Version string
	Took    time.Duration
	At      time.Time
}

func putVarint(b []byte, v int32) []byte {
	u := uint32(v)
	for u >= 0x80 {
		b = append(b, byte(u)|0x80)
		u >>= 7
	}
	return append(b, byte(u))
}

func readVarint(r io.ByteReader) (int32, error) {
	var u uint32
	for i := 0; i < 5; i++ {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		u |= uint32(c&0x7f) << (7 * i)
		if c&0x80 == 0 {
			return int32(u), nil
		}
	}
	return 0, errors.New("varint too long")
}

func framed(body []byte) []byte {
	return append(putVarint(nil, int32(len(body))), body...)
}

func ping(host string, port int, timeout time.Duration) (*Ping, error) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	conn.SetDeadline(start.Add(timeout))

	hello := putVarint([]byte{0x00}, -1)
	hello = putVarint(hello, int32(len(host)))
	hello = append(hello, host...)
	hello = append(hello, byte(port>>8), byte(port))
	hello = putVarint(hello, 1)
	if _, err := conn.Write(append(framed(hello), framed([]byte{0x00})...)); err != nil {
		return nil, err
	}

	r := bufio.NewReader(io.LimitReader(conn, 1<<20))
	if _, err := readVarint(r); err != nil {
		return nil, err
	}
	if id, err := readVarint(r); err != nil || id != 0 {
		return nil, errors.New("unexpected answer to the status request")
	}
	n, err := readVarint(r)
	if err != nil || n < 0 || n > 1<<20 {
		return nil, errors.New("unexpected length in the status answer")
	}
	raw := make([]byte, n)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, err
	}
	var s struct {
		Version struct{ Name string }
		Players struct {
			Max, Online int
			Sample      []struct{ Name string }
		}
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	p := &Ping{Online: s.Players.Online, Max: s.Players.Max, Version: s.Version.Name, Took: time.Since(start), At: start}
	for _, x := range s.Players.Sample {
		if reName.MatchString(x.Name) {
			p.Names = append(p.Names, x.Name)
		}
	}
	return p, nil
}
