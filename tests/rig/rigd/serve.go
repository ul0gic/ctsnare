// Does:  Starts HTTP or HTTPS handlers on one or more listen addresses and blocks until the process is killed.
// Holds: A listen failure ends the process with a message; the HTTPS certificate is made fresh in memory, self-signed and written nowhere, so nothing can be told to trust it.

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"time"
)

func serve(addrs string, h http.Handler) { serveMode(addrs, h, false) }

func serveTLS(addrs string, h http.Handler) { serveMode(addrs, h, true) }

func serveMode(addrs string, h http.Handler, secure bool) {
	errs := make(chan error, 1)
	srv := &http.Server{Handler: h} //nolint:gosec // rig receivers face only the client under test inside the rig's namespace, and a header timeout would cut off the slow client a proof observes
	if secure {
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{selfSigned()}}
	}
	for _, a := range listenAddrs(addrs) {
		l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", a)
		if err != nil {
			fatal("listen %s: %v", a, err)
		}
		if secure {
			go func() { errs <- srv.ServeTLS(l, "", "") }()
		} else {
			go func() { errs <- srv.Serve(l) }()
		}
	}
	fatal("serve: %v", <-errs)
}

func selfSigned() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		fatal("tls key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "rigd untrusted receiver"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("192.0.9.10")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		fatal("tls cert: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
