package pki

import (
	"crypto/rand"
	"crypto/x509"
	"testing"
	"time"
)

func TestIssueAndVerifyClient(t *testing.T) {
	t.Parallel()
	ca, _, err := NewCA("test")
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, csrPEM, err := NewDeviceKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	certPEM, cert, err := ca.IssueClient(csrPEM, "alice", "dev1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		t.Fatal("empty PEM")
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	id, err := IdentityOf(cert)
	if err != nil || id.Operator != "alice" || id.DeviceID != "dev1" {
		t.Fatalf("identity = %+v, %v", id, err)
	}

	other, _, _ := NewCA("other")
	_, otherCert, _ := other.IssueClient(csrPEM, "alice", "dev1", time.Hour)
	if _, err := otherCert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err == nil {
		t.Fatal("foreign CA cert verified")
	}

	csr2, err := CSRForKey(keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ca.IssueClient(csr2, "alice", "dev1", time.Hour); err != nil {
		t.Fatal(err)
	}
}

func TestIssueClientRejects(t *testing.T) {
	t.Parallel()
	ca, _, _ := NewCA("test")
	_, csrPEM, _ := NewDeviceKeyAndCSR()
	if _, _, err := ca.IssueClient(csrPEM, "Bad/Name", "d", time.Hour); err == nil {
		t.Fatal("accepted invalid operator")
	}
	if _, _, err := ca.IssueClient([]byte("garbage"), "alice", "d", time.Hour); err == nil {
		t.Fatal("accepted garbage CSR")
	}
}

func TestVerifyClientIgnoringExpiry(t *testing.T) {
	t.Parallel()
	ca, _, _ := NewCA("test")
	_, csrPEM, _ := NewDeviceKeyAndCSR()
	_, expired, err := ca.IssueClient(csrPEM, "alice", "dev1", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !time.Now().After(expired.NotAfter) {
		t.Fatal("test cert not expired")
	}
	id, err := ca.VerifyClientIgnoringExpiry(expired)
	if err != nil || id.Operator != "alice" || id.DeviceID != "dev1" || id.Serial != expired.SerialNumber.Text(16) {
		t.Fatalf("expired cert: %+v, %v", id, err)
	}
	other, _, _ := NewCA("other")
	_, foreign, _ := other.IssueClient(csrPEM, "alice", "dev1", -time.Minute)
	if _, err := ca.VerifyClientIgnoringExpiry(foreign); err == nil {
		t.Fatal("foreign CA cert verified")
	}
	srvPEM, _, err := ca.IssueServer([]string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	srv, _ := ParseCertPEM(srvPEM)
	if _, err := ca.VerifyClientIgnoringExpiry(srv); err == nil {
		t.Fatal("server-auth cert verified as a client cert")
	}

	tmpl := *expired
	tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, ca.Cert, expired.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	noEKU, _ := x509.ParseCertificate(der)
	if _, err := IdentityOf(noEKU); err != nil {
		t.Fatalf("test cert lacks a device identity: %v", err)
	}
	if _, err := ca.VerifyClientIgnoringExpiry(noEKU); err == nil {
		t.Fatal("device cert without client-auth EKU verified")
	}
}
