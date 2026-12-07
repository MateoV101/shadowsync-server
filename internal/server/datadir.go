package server

import (
	"crypto/tls"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/MateoV101/shadowsync-server/internal/pki"
)

type DataDir string

func (d DataDir) CA() string { return filepath.Join(string(d), "ca") }

func (d DataDir) ServerCert() string { return filepath.Join(string(d), "server.crt") }

func (d DataDir) ServerKey() string { return filepath.Join(string(d), "server.key") }

func (d DataDir) Blobs() string { return filepath.Join(string(d), "blobs") }

func (d DataDir) Tmp() string { return filepath.Join(string(d), "tmp") }

func (d DataDir) MasterKey() string { return filepath.Join(string(d), "master.key") }

func (d DataDir) SetupCode() string { return filepath.Join(string(d), "setup-code") }

func EnsureCA(dir DataDir, hosts []string) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir.CA(), "ca.key")); err == nil {
		return false, nil
	}
	if err := os.MkdirAll(string(dir), 0o700); err != nil {
		return false, err
	}
	ca, caKey, err := pki.NewCA("shadowsync")
	if err != nil {
		return false, err
	}
	if err := pki.SaveCA(dir.CA(), ca, caKey); err != nil {
		return false, err
	}
	return true, writeServerCert(dir, ca, hosts)
}

func writeServerCert(dir DataDir, ca *pki.CA, hosts []string) error {
	certPEM, keyPEM, err := ca.IssueServer(hosts)
	if err != nil {
		return err
	}

	chain := slices.Concat(certPEM, ca.CertPEM)
	if err := os.WriteFile(dir.ServerCert(), chain, 0o644); err != nil {
		return err
	}
	return os.WriteFile(dir.ServerKey(), keyPEM, 0o600)
}

func LoadServerCert(dir DataDir) (tls.Certificate, error) {
	c, err := tls.LoadX509KeyPair(dir.ServerCert(), dir.ServerKey())
	if err != nil {
		return c, fmt.Errorf("load server cert: %w", err)
	}
	return c, nil
}
