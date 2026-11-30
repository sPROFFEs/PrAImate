package hosttls

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPSRecoversMissingIntermediateWithoutTrustingIt(t *testing.T) {
	const issuer = "https://issuer.invalid/intermediate.cer"
	const rootIssuer = "https://issuer.invalid/root.cer"
	sign := func(name string, serial int64, ca bool, aia string, parent *x509.Certificate, key *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		t.Helper()
		subjectKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{
			Subject: pkix.Name{CommonName: name}, SerialNumber: big.NewInt(serial),
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			IsCA: ca, BasicConstraintsValid: true,
		}
		if ca {
			template.KeyUsage = x509.KeyUsageCertSign
		} else {
			template.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
			template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		}
		if aia != "" {
			template.IssuingCertificateURL = []string{aia}
		}
		if parent == nil {
			parent, key = template, subjectKey
		}
		der, err := x509.CreateCertificate(rand.Reader, template, parent, subjectKey.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return cert, subjectKey
	}
	root, rootKey := sign("fixture root", 1, true, "", nil, nil)
	intermediate, interKey := sign("fixture intermediate", 2, true, rootIssuer, root, rootKey)
	leaf, leafKey := sign("fixture endpoint", 3, false, issuer, intermediate, interKey)
	decoy, _ := sign("fixture intermediate", 4, true, "", root, rootKey)
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf.Raw}, PrivateKey: leafKey}}}
	server.StartTLS()
	defer server.Close()
	rootPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw}))
	rootTrust, err := json.Marshal(Trust{Authorities: rootPEM})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, trust string
		download    *x509.Certificate
		wantOK      bool
	}{
		{"issuer unavailable", string(rootTrust), nil, false},
		{"wrong signing key", string(rootTrust), decoy, false},
		{"missing intermediate", string(rootTrust), intermediate, true},
		{"untrusted root even when downloaded", "", intermediate, false},
		{"legacy leaf pin", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			client, err := clientWithIssuers(server.URL, tc.trust, 4*time.Second, func(_ context.Context, address string) (*x509.Certificate, error) {
				attempts.Add(1)
				switch address {
				case issuer:
					return tc.download, nil
				case rootIssuer:
					return root, nil
				default:
					return nil, errors.New("unexpected issuer URL")
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			before := requests.Load()
			res, err := client.Get(server.URL)
			if res != nil {
				res.Body.Close()
			}
			if tc.wantOK {
				if err != nil || res.StatusCode != http.StatusNoContent || requests.Load() != before+1 {
					t.Fatalf("verified request failed: %v", err)
				}
			} else {
				var unknown x509.UnknownAuthorityError
				if !errors.As(err, &unknown) || requests.Load() != before {
					t.Fatalf("expected a TLS issuer error before any HTTP request, got %v", err)
				}
			}
			wantAttempts := int32(1)
			switch tc.name {
			case "legacy leaf pin":
				wantAttempts = 0
			case "untrusted root even when downloaded":
				wantAttempts = 2
			}
			if got := attempts.Load(); got != wantAttempts {
				t.Fatalf("issuer lookups = %d, want %d", got, wantAttempts)
			}
		})
	}

	// The issuer cannot make a certificate for the wrong hostname usable.
	wrongHost := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	client, err := clientWithIssuers(wrongHost, string(rootTrust), time.Second, func(context.Context, string) (*x509.Certificate, error) {
		t.Error("attempted issuer recovery despite a hostname mismatch")
		return intermediate, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	res, err := client.Get(wrongHost)
	if res != nil {
		res.Body.Close()
	}
	var mismatch x509.HostnameError
	if !errors.As(err, &mismatch) {
		t.Fatalf("expected a hostname error: %v", err)
	}

}

func TestAIANeverDialsPrivateOrSpecialUseAddresses(t *testing.T) {
	for _, ip := range []string{
		"0.0.0.1", "10.0.0.1", "127.0.0.1", "100.100.100.200", "169.254.169.254", "168.63.129.16",
		"192.168.1.1", "192.0.2.1", "198.18.0.1", "240.0.0.1", "::1", "::ffff:127.0.0.1", "fe80::1",
		"fd00::1", "64:ff9b::7f00:1", "2002:7f00:1::1",
	} {
		if publicIssuerIP(netip.MustParseAddr(ip)) {
			t.Errorf("issuer policy allowed %s", ip)
		}
	}
	for _, ip := range []string{"1.1.1.1", "2606:4700::1"} {
		if !publicIssuerIP(netip.MustParseAddr(ip)) {
			t.Errorf("issuer policy rejected %s", ip)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := fetchIssuer(ctx, "http://127.0.0.1/issuer"); err == nil || !strings.Contains(err.Error(), "does not resolve to a public address") {
		t.Fatalf("AIA request did not stop before dialing the private address: %v", err)
	}
	for _, address := range []string{"file:///tmp/ca.pem", "http://user:password@issuer.invalid/ca", "http://issuer.invalid:8000/ca"} {
		if _, err := fetchIssuer(ctx, address); err == nil || err.Error() != "unsupported issuer URL" {
			t.Errorf("issuer attempted to use an unsupported URL: %v", err)
		}
	}
}
