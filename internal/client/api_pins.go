package client

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
)

const apiPinsEnv = "ANKRA_API_SPKI_PINS"

var (
	errInvalidPins = errors.New("ANKRA_API_SPKI_PINS must contain comma-separated sha256/<base64> public key pins")
	errPinMismatch = errors.New("API certificate public key does not match ANKRA_API_SPKI_PINS")
)

// pinAPITransport adds a leaf-key check after normal TLS verification, including
// on resumed sessions. Only API transports use it; presigned storage URLs and
// downloads from unrelated services have their own certificate authorities.
func pinAPITransport(base http.RoundTripper) http.RoundTripper {
	raw, configured := os.LookupEnv(apiPinsEnv)
	if !configured {
		return base
	}
	pins := make(map[[sha256.Size]byte]bool)
	for _, entry := range strings.Split(raw, ",") {
		encoded, prefixed := strings.CutPrefix(strings.TrimSpace(entry), "sha256/")
		decoded, decodeError := base64.StdEncoding.Strict().DecodeString(encoded)
		if !prefixed || decodeError != nil || len(decoded) != sha256.Size {
			return &pinnedTransport{refusal: errInvalidPins}
		}
		pins[[sha256.Size]byte(decoded)] = true
	}
	transport, ok := base.(*http.Transport)
	//nolint:staticcheck // Both the legacy and current dial hooks bypass TLSClientConfig.
	if !ok || transport.DialTLS != nil || transport.DialTLSContext != nil {
		return &pinnedTransport{refusal: errors.New("cannot enforce API pins with a custom TLS transport")}
	}
	transport = transport.Clone()
	configuration := transport.TLSClientConfig
	if configuration == nil {
		configuration = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	configuration.InsecureSkipVerify = false
	verify := configuration.VerifyConnection
	configuration.VerifyConnection = func(state tls.ConnectionState) error {
		if verify != nil {
			if verifyError := verify(state); verifyError != nil {
				return verifyError
			}
		}
		if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 ||
			!pins[sha256.Sum256(state.PeerCertificates[0].RawSubjectPublicKeyInfo)] {
			return errPinMismatch
		}
		return nil
	}
	transport.TLSClientConfig = configuration
	return &pinnedTransport{base: transport}
}

// pinnedTransport also refuses non-TLS redirects before sending any bytes.
// A configuration error is returned on first use, not at CLI startup.
type pinnedTransport struct {
	base    *http.Transport
	refusal error
}

func (transport *pinnedTransport) CloseIdleConnections() {
	if transport.base != nil {
		transport.base.CloseIdleConnections()
	}
}

func (transport *pinnedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if transport.refusal == nil && request.URL.Scheme == schemeHTTPS {
		return transport.base.RoundTrip(request)
	}
	if request.Body != nil {
		_ = request.Body.Close()
	}
	if transport.refusal != nil {
		return nil, transport.refusal
	}
	return nil, errors.New("API public key pinning requires HTTPS")
}
