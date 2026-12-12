package cert

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Authority holds the local Root CA and dynamically signs per-host TLS certificates.
type Authority struct {
	CertPath string
	KeyPath  string
	CertPEM  []byte
	caCert   *x509.Certificate
	caKey    *rsa.PrivateKey
	leafKey  *rsa.PrivateKey

	mu    sync.RWMutex
	cache map[string]*tls.Certificate
}

// EnsureCA loads a valid existing Root CA from certsDir or generates a new RSA-2048 Root CA.
func EnsureCA(certsDir string) (*Authority, error) {
	if err := os.MkdirAll(certsDir, 0o755); err != nil {
		return nil, err
	}
	certPath := filepath.Join(certsDir, "ca.crt")
	keyPath := filepath.Join(certsDir, "ca.key")

	leafKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate leaf key: %w", err)
	}

	if loaded, loadErr := tryLoadExisting(certPath, keyPath, leafKey); loadErr == nil {
		return loaded, nil
	}

	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate CA key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"Local Network Service"},
			CommonName:   "Local Service Root CA",
		},
		NotBefore:             now.Add(-24 * time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("create CA cert: %w", err)
	}
	caCert, err := x509.ParseCertificate(derBytes)
	if err != nil {
		return nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	pkcs8Key, err := x509.MarshalPKCS8PrivateKey(caKey)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Key})

	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return nil, err
	}

	return &Authority{
		CertPath: certPath,
		KeyPath:  keyPath,
		CertPEM:  certPEM,
		caCert:   caCert,
		caKey:    caKey,
		leafKey:  leafKey,
		cache:    make(map[string]*tls.Certificate),
	}, nil
}

func tryLoadExisting(certPath, keyPath string, leafKey *rsa.PrivateKey) (*Authority, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	cBlock, _ := pem.Decode(certPEM)
	if cBlock == nil {
		return nil, fmt.Errorf("invalid CA cert PEM")
	}
	caCert, err := x509.ParseCertificate(cBlock.Bytes)
	if err != nil {
		return nil, err
	}
	if time.Until(caCert.NotAfter) < 30*24*time.Hour || !caCert.IsCA {
		return nil, fmt.Errorf("CA cert expired or not CA")
	}
	kBlock, _ := pem.Decode(keyPEM)
	if kBlock == nil {
		return nil, fmt.Errorf("invalid CA key PEM")
	}
	var caKey *rsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(kBlock.Bytes); err == nil {
		if rk, ok := parsed.(*rsa.PrivateKey); ok {
			caKey = rk
		}
	}
	if caKey == nil {
		rk, err := x509.ParsePKCS1PrivateKey(kBlock.Bytes)
		if err != nil {
			return nil, err
		}
		caKey = rk
	}

	return &Authority{
		CertPath: certPath,
		KeyPath:  keyPath,
		CertPEM:  certPEM,
		caCert:   caCert,
		caKey:    caKey,
		leafKey:  leafKey,
		cache:    make(map[string]*tls.Certificate),
	}, nil
}

// GetCertificateForHost returns a cached TLS certificate signed by the Root CA for host.
func (a *Authority) GetCertificateForHost(host string) (*tls.Certificate, error) {
	clean := strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(clean); err == nil && h != "" {
		clean = h
	}
	if clean == "" {
		clean = "localhost"
	}

	a.mu.RLock()
	if cached, ok := a.cache[clean]; ok {
		a.mu.RUnlock()
		return cached, nil
	}
	a.mu.RUnlock()

	a.mu.Lock()
	defer a.mu.Unlock()
	if cached, ok := a.cache[clean]; ok {
		return cached, nil
	}

	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"Local Network Service"},
			CommonName:   clean,
		},
		NotBefore:             now.Add(-24 * time.Hour),
		NotAfter:              now.AddDate(2, 2, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}
	if ip := net.ParseIP(clean); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{clean}
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, a.caCert, &a.leafKey.PublicKey, a.caKey)
	if err != nil {
		return nil, err
	}
	leafCert := &tls.Certificate{
		Certificate: [][]byte{derBytes, a.caCert.Raw},
		PrivateKey:  a.leafKey,
	}
	a.cache[clean] = leafCert
	return leafCert, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	s, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, err
	}
	if s.Sign() <= 0 {
		return big.NewInt(1), nil
	}
	return s, nil
}
