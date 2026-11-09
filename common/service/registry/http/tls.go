package http

import (
	"crypto/tls"
	"fmt"
	"os"
	"strings"
)

const (
	// Internal TLS ENV
	internalTLSEnable        = "INTERNAL_TLS_ENABLED"
	internalVerifyClientCert = "INTERNAL_VERIFY_CLIENT_CERT"
	internalTLSKeyPath       = "INTERNAL_TLS_KEY_PATH"
	internalTLSCertPath      = "INTERNAL_TLS_CERT_PATH"
)

// InternalTLSEnabled returns true if internal TLS enabled
func InternalTLSEnabled() bool {
	return strings.ToLower(os.Getenv(internalTLSEnable)) == "true"
}

// GetInternalCertPair used to get internal cert and key pair from environment
func GetInternalCertPair() (tls.Certificate, error) {
	crtPath := os.Getenv(internalTLSCertPath)
	keyPath := os.Getenv(internalTLSKeyPath)
	return tls.LoadX509KeyPair(crtPath, keyPath)
}

// GetInternalTLSConfig return a tls.Config for internal https communicate
func GetInternalTLSConfig() (*tls.Config, error) {
	// generate key pair
	cert, err := GetInternalCertPair()
	if err != nil {
		return nil, fmt.Errorf("internal TLS enabled but can't get cert file %w", err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
	}, nil
}
