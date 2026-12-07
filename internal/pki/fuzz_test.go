package pki

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

func FuzzIdentityOf(f *testing.F) {
	ca, _, err := NewCA("fuzz")
	if err != nil {
		f.Fatal(err)
	}
	_, csr, err := NewDeviceKeyAndCSR()
	if err != nil {
		f.Fatal(err)
	}
	_, cert, err := ca.IssueClient(csr, "alice", "0123456789abcdef", time.Hour)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(cert.Raw, "alice", deviceURI("dev1").String())
	f.Add([]byte{}, "", "")
	f.Add([]byte{0x30, 0x03, 0x02, 0x01, 0x00}, "../admin", "urn:x:device:")
	f.Fuzz(func(t *testing.T, der []byte, cn, uri string) {
		check := func(c *x509.Certificate) {
			id, err := IdentityOf(c)
			if err != nil {
				return
			}
			if !pathnorm.ValidOperator(id.Operator) || id.Operator != c.Subject.CommonName || id.DeviceID == "" {
				t.Fatalf("accepted %+v from CN %q", id, c.Subject.CommonName)
			}
		}
		if c, err := x509.ParseCertificate(der); err == nil {
			check(c)
		}
		c := &x509.Certificate{Subject: pkix.Name{CommonName: cn}, SerialNumber: big.NewInt(1)}
		if u, err := url.Parse(uri); err == nil {
			c.URIs = []*url.URL{u}
		}
		check(c)
	})
}
