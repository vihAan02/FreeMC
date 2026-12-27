package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// The page on Vercel and this helper know each other by certificate, not by
// address. The helper won't finish a handshake with anyone who can't show the
// client certificate, and Vercel's side won't talk to a server that can't
// show the matching server one. No domain and no outside authority needed.
const certName = "mcdash-helper"

type linkKey struct {
	URL  string `json:"url"`
	CA   string `json:"ca"`
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

func tlsConfig(dir string) (*tls.Config, error) {
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "server.crt"), filepath.Join(dir, "server.key"))
	if err != nil {
		return nil, errors.New("not linked to a page yet; run: sudo mcdash link <server address>")
	}
	ca, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("the saved certificate can't be read")
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair},
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, NextProtos: []string{"http/1.1"},
	}, nil
}

func pemOf(kind string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
}

// runLink makes a fresh pair of certificates and prints the one line that
// goes into the page's settings on Vercel. Running it again cuts off the old
// line.
func runLink(cfg Config, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: sudo mcdash link <address the page can reach>, such as 203.0.113.7 or play.example.com:8443")
	}
	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return err
	}
	host := args[0]
	if h, p, err := net.SplitHostPort(host); err == nil {
		host, port = h, p
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("%q isn't a port", port)
	}
	if net.ParseIP(host) == nil && !regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?\.)+[a-zA-Z][a-zA-Z0-9-]*$`).MatchString(host) {
		return fmt.Errorf("%q isn't an address", host)
	}
	now := time.Now().Add(-time.Hour)
	end := now.AddDate(10, 0, 0)
	serial := func() *big.Int {
		n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
		return n
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	ca := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "mcdash"}, NotBefore: now, NotAfter: end,
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return err
	}
	if ca, err = x509.ParseCertificate(caDER); err != nil {
		return err
	}
	leaf := func(name string, use x509.ExtKeyUsage) (crt, key []byte, err error) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, nil, err
		}
		der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber: serial(), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, NotBefore: now, NotAfter: end,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{use},
		}, ca, &k.PublicKey, caKey)
		if err != nil {
			return nil, nil, err
		}
		kd, err := x509.MarshalPKCS8PrivateKey(k)
		return pemOf("CERTIFICATE", der), pemOf("PRIVATE KEY", kd), err
	}
	sc, sk, err := leaf(certName, x509.ExtKeyUsageServerAuth)
	if err != nil {
		return err
	}
	cc, ck, err := leaf("mcdash-page", x509.ExtKeyUsageClientAuth)
	if err != nil {
		return err
	}
	// The authority's own key is dropped here, so nobody can ever issue a
	// second client certificate.
	for name, b := range map[string][]byte{"ca.crt": pemOf("CERTIFICATE", caDER), "server.crt": sc, "server.key": sk, "address": []byte(net.JoinHostPort(host, port) + "\n")} {
		if err := writePrivate(cfg.StateDir, name, b); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(linkKey{"https://" + net.JoinHostPort(host, port), string(pemOf("CERTIFICATE", caDER)), string(cc), string(ck)})
	fmt.Println("mcd1." + base64.RawURLEncoding.EncodeToString(b))
	fmt.Fprintln(os.Stderr, "\nThat line is a secret. Paste it into Vercel as MC_HELPER, with the type Secret, and nowhere else.")
	if os.Getenv("MCDASH_INSTALLING") == "" {
		fmt.Fprintln(os.Stderr, "Then restart the helper: sudo systemctl restart mcdash")
	}
	return nil
}

// writePrivate saves a file that only the dashboard's own user can read.
func writePrivate(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, tmp := filepath.Join(dir, name), filepath.Join(dir, name+".new")
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Close()
	}
	if err != nil {
		return err
	}
	if os.Getuid() == 0 {
		if u, err := user.Lookup("mcdash"); err == nil {
			uid, _ := strconv.Atoi(u.Uid)
			gid, _ := strconv.Atoi(u.Gid)
			if err := errors.Join(os.Chown(dir, uid, gid), os.Chown(tmp, uid, gid)); err != nil {
				return err
			}
		}
	}
	return os.Rename(tmp, file)
}
