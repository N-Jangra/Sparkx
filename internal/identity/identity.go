// Package identity tells SparkX devices apart by their TLS keys. A device
// proves it holds its key in every handshake; the user checks its code once.
package identity

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
)

// peerProtocol is offered by SparkX devices, so that only they, and never a
// browser, are asked for a client certificate.
const peerProtocol = "sparkx-peer"

// Fingerprint is the hex SHA-256 of a DER certificate.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// Of returns the fingerprint of this device's own certificate.
func Of(cert tls.Certificate) string {
	if len(cert.Certificate) == 0 {
		return ""
	}
	return Fingerprint(cert.Certificate[0])
}

// Code is the part people compare: 64 bits, too many to forge a match for.
func Code(fingerprint string) string {
	if len(fingerprint) < 16 {
		return ""
	}
	f := strings.ToUpper(fingerprint[:16])
	return f[0:4] + "-" + f[4:8] + "-" + f[8:12] + "-" + f[12:]
}

// FromRequest returns the fingerprint of the SparkX device that made r, or ""
// for browsers and unencrypted requests.
func FromRequest(r *http.Request) string {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	return Fingerprint(r.TLS.PeerCertificates[0].Raw)
}

// RequestPeerCerts makes a server config ask SparkX devices for their certificate.
func RequestPeerCerts(config *tls.Config) {
	base := config.Clone()
	config.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if !slices.Contains(hello.SupportedProtos, peerProtocol) {
			return nil, nil
		}
		peer := base.Clone()
		peer.ClientAuth = tls.RequestClientCert
		peer.NextProtos = []string{"http/1.1"}
		return peer, nil
	}
}

// ClientConfig connects to another device as own. When want is set, the other
// side must hold exactly that key.
func ClientConfig(own tls.Certificate, want string) *tls.Config {
	config := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // self-signed: the key itself is checked below
		NextProtos:         []string{peerProtocol, "http/1.1"},
		VerifyConnection: func(state tls.ConnectionState) error {
			if want != "" && (len(state.PeerCertificates) == 0 || Fingerprint(state.PeerCertificates[0].Raw) != want) {
				return errors.New("device identity does not match: someone may be impersonating it")
			}
			return nil
		},
	}
	if len(own.Certificate) > 0 {
		config.Certificates = []tls.Certificate{own}
	}
	return config
}
