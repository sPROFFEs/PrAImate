package hosttls

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

const (
	issuerTimeout = 3 * time.Second
	maxIssuerSize = 64 << 10
	maxIssuerURLs = 6
)

type issuerFetcher func(context.Context, string) (*x509.Certificate, error)

// verifyServerChain only uses downloaded certificates as intermediates. The
// original roots, DNS name, server-auth usage and validity checks still apply.
func verifyServerChain(ctx context.Context, peer []*x509.Certificate, host string, roots *x509.CertPool, fetch issuerFetcher) error {
	if len(peer) == 0 {
		return errors.New("host presented no certificate")
	}
	leaf := peer[0]
	options := x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: x509.NewCertPool()}
	for _, cert := range peer[1:] {
		options.Intermediates.AddCert(cert)
	}
	_, originalErr := leaf.Verify(options)
	var unknown x509.UnknownAuthorityError
	if originalErr == nil || !errors.As(originalErr, &unknown) || leaf.VerifyHostname(host) != nil {
		return originalErr
	}

	ctx, cancel := context.WithTimeout(ctx, issuerTimeout)
	defer cancel()
	visited := map[string]bool{}
	downloaded := map[string]*x509.Certificate{}
	queue := []*x509.Certificate{leaf}
	presented := peer[1:]
	for len(queue) > 0 && ctx.Err() == nil {
		cert := queue[0]
		queue = queue[1:]
		key := string(cert.Raw)
		if visited[key] || selfSigned(cert) {
			continue
		}
		visited[key] = true
		for _, parent := range presented {
			if issuesCertificate(parent, cert) {
				queue = append(queue, parent)
			}
		}
		for _, address := range cert.IssuingCertificateURL {
			if ctx.Err() != nil {
				break
			}
			parent, attempted := downloaded[address]
			if !attempted {
				if len(downloaded) == maxIssuerURLs {
					break
				}
				parent, _ = fetch(ctx, address)
				downloaded[address] = parent
			}
			if parent == nil || selfSigned(parent) || !issuesCertificate(parent, cert) {
				continue
			}
			options.Intermediates.AddCert(parent)
			if _, err := leaf.Verify(options); err == nil {
				return nil
			}
			queue = append(queue, parent)
		}
	}
	return originalErr
}

func issuesCertificate(parent, child *x509.Certificate) bool {
	return bytes.Equal(child.RawIssuer, parent.RawSubject) && child.CheckSignatureFrom(parent) == nil
}

func selfSigned(cert *x509.Certificate) bool {
	return bytes.Equal(cert.RawSubject, cert.RawIssuer) &&
		cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) == nil
}

// AIA URIs come from an unauthenticated peer. Use a separate, credential-free
// transport with no proxy or redirects. Resolve once and dial a checked IP.
var issuerHTTP = &http.Client{
	Timeout:       issuerTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DialContext:            dialPublicIssuer,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 16 << 10,
	},
}

func fetchIssuer(ctx context.Context, address string) (*x509.Certificate, error) {
	u, err := url.Parse(address)
	if err != nil || len(address) > 2048 || u.User != nil || u.Hostname() == "" ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		(u.Port() != "" && !((u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443"))) {
		return nil, errors.New("unsupported issuer URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := issuerHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("issuer response was not successful")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIssuerSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxIssuerSize {
		return nil, errors.New("issuer certificate exceeds 64 KiB")
	}
	if block, _ := pem.Decode(body); block != nil && block.Type == "CERTIFICATE" {
		body = block.Bytes
	}
	return x509.ParseCertificate(body)
}

func dialPublicIssuer(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	err = errors.New("issuer URL does not resolve to a public address")
	for _, ip := range ips {
		if !publicIssuerIP(ip) {
			continue
		}
		conn, dialErr := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		err = dialErr
	}
	return nil, err
}

var nonPublicIssuerRanges = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), // Azure platform services
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicIssuerIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return false
	}
	for _, prefix := range nonPublicIssuerRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
