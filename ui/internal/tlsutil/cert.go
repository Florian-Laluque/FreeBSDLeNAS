// Package tlsutil — certificat self-signé généré au premier boot.
package tlsutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Ensure renvoie les chemins certificat/clé. Le certificat est persisté dans dir
// (normalement /conf/ui, écrit pendant cfg-write quand /conf est en RW).
// Si dir est en lecture seule — premier boot avant la première écriture de
// configuration — on replie sur /var/db/nas/tls, dans le root en RAM.
func Ensure(dir string) (certPath, keyPath string, err error) {
	certPath = filepath.Join(dir, "tls.crt")
	keyPath = filepath.Join(dir, "tls.key")
	if exists(certPath) && exists(keyPath) {
		return certPath, keyPath, nil
	}

	crt, key, err := generate()
	if err != nil {
		return "", "", err
	}
	if err := write(dir, certPath, keyPath, crt, key); err == nil {
		return certPath, keyPath, nil
	} else {
		fallback := os.Getenv("NAS_TLS_FALLBACK")
		if fallback == "" {
			fallback = "/var/db/nas/tls"
		}
		certPath = filepath.Join(fallback, "tls.crt")
		keyPath = filepath.Join(fallback, "tls.key")
		if exists(certPath) && exists(keyPath) {
			return certPath, keyPath, nil
		}
		if err2 := write(fallback, certPath, keyPath, crt, key); err2 != nil {
			return "", "", fmt.Errorf("écriture certificat: %w (repli: %v)", err, err2)
		}
	}
	return certPath, keyPath, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func write(dir, certPath, keyPath string, crt, key []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		return err
	}
	return os.WriteFile(certPath, crt, 0o644)
}

func generate() ([]byte, []byte, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("clé TLS: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, fmt.Errorf("numéro de série: %w", err)
	}

	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "FreeBSDLeNAS", Organization: []string{"FreeBSDLeNAS"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{"localhost", "nas.local"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, fmt.Errorf("certificat: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, fmt.Errorf("clé EC: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}
