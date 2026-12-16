// Does:  Builds the fixture test authority and the certificates, precertificates and TBS bytes the log entries carry.
// Holds: Every key derives from the log's seed, so one spec always yields the same certificate bytes.

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"math/big"
	"time"
)

var (
	oidPoison = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 4, 3}
	oidPad    = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 99999, 1}
)

type issuer struct {
	key         ed25519.PrivateKey
	cert        *x509.Certificate
	der         []byte
	fingerprint [32]byte
	keyHash     [32]byte
}

type authority struct {
	seed    []byte
	root    *issuer
	issuers map[string]*issuer
	leafKey ed25519.PrivateKey
}

type built struct {
	der    []byte
	tbs    []byte
	pre    []byte
	issuer *issuer
}

func keyFor(seed []byte, label string) ed25519.PrivateKey {
	h := sha256.Sum256(append(append([]byte{}, seed...), label...))
	return ed25519.NewKeyFromSeed(h[:])
}

func newIssuer(seed []byte, label string, subject pkix.Name, parent *issuer) (*issuer, error) {
	key := keyFor(seed, label)
	tmpl := &x509.Certificate{
		SerialNumber:          serialFor("ca:" + label),
		Subject:               subject,
		NotBefore:             time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2045, 1, 1, 0, 0, 0, 0, time.UTC),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	signer, signerCert := key, tmpl
	if parent != nil {
		signer, signerCert = parent.key, parent.cert
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signerCert, key.Public(), signer)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &issuer{key: key, cert: cert, der: der, fingerprint: sha256.Sum256(der), keyHash: sha256.Sum256(cert.RawSubjectPublicKeyInfo)}, nil
}

func newAuthority(seed []byte) (*authority, error) {
	root, err := newIssuer(seed, "root", pkix.Name{Organization: []string{"Fixture Test Authority"}, CommonName: "Fixture Test Root"}, nil)
	if err != nil {
		return nil, err
	}
	return &authority{seed: seed, root: root, issuers: map[string]*issuer{}, leafKey: keyFor(seed, "leaf")}, nil
}

func (a *authority) issuerFor(org, cn string) (*issuer, error) {
	id := org + "\x00" + cn
	if is, ok := a.issuers[id]; ok {
		return is, nil
	}
	name := pkix.Name{CommonName: cn}
	if org != "" {
		name.Organization = []string{org}
	}
	is, err := newIssuer(a.seed, "issuer:"+id, name, a.root)
	if err != nil {
		return nil, err
	}
	a.issuers[id] = is
	return is, nil
}

func serialFor(label string) *big.Int {
	h := sha256.Sum256([]byte(label))
	h[0] &= 0x7f
	return new(big.Int).SetBytes(h[:16])
}

func (a *authority) build(e entrySpec, index uint64, now time.Time) (built, error) {
	notBefore, err := parseTime(e.NotBefore, now)
	if err != nil {
		return built{}, fmt.Errorf("not_before: %w", err)
	}
	notAfter := notBefore.Add(90 * 24 * time.Hour)
	if e.NotAfter != "" {
		if notAfter, err = parseTime(e.NotAfter, now); err != nil {
			return built{}, fmt.Errorf("not_after: %w", err)
		}
	}
	is, err := a.issuerFor(e.IssuerOrg, e.IssuerCN)
	if err != nil {
		return built{}, err
	}
	sans := e.SANs
	if len(sans) == 0 && e.CN != "" {
		sans = []string{e.CN}
	}
	tmpl := &x509.Certificate{
		SerialNumber: serialFor(fmt.Sprintf("leaf:%d:%s:%s", index, e.CN, notBefore)),
		Subject:      pkix.Name{CommonName: e.CN},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		DNSNames:     sans,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	return a.signPadded(tmpl, is, a.leafKeyFor(e.SubjectKey), e.precert(), e.PadToBytes)
}

// Does:  Gives the leaf key an entry's subject_key label selects: the label's own key, or the one shared key when the label is empty.
func (a *authority) leafKeyFor(label string) ed25519.PrivateKey {
	if label == "" {
		return a.leafKey
	}
	return keyFor(a.seed, "subject:"+label)
}

// Does:  Signs the certificate, growing a padding extension until its DER (the precertificate's, for a precert) is pad bytes long; a pad of 0 signs it as it is.
func (a *authority) signPadded(tmpl *x509.Certificate, is *issuer, leaf ed25519.PrivateKey, precert bool, pad int) (built, error) {
	padLen := 0
	for attempt := 0; attempt < 8; attempt++ {
		out, err := a.sign(tmpl, is, leaf, precert, padLen)
		if err != nil {
			return built{}, err
		}
		if pad == 0 {
			return out, nil
		}
		got := len(out.der)
		if precert {
			got = len(out.pre)
		}
		if got == pad {
			return out, nil
		}
		padLen += pad - got
		if padLen < 0 {
			padLen = 0
		}
	}
	return built{}, fmt.Errorf("cannot size certificate to %d bytes", pad)
}

func (a *authority) sign(tmpl *x509.Certificate, is *issuer, leaf ed25519.PrivateKey, precert bool, padLen int) (built, error) {
	t := *tmpl
	if padLen > 0 {
		t.ExtraExtensions = append(t.ExtraExtensions, pkix.Extension{Id: oidPad, Value: make([]byte, padLen)})
	}
	final, err := x509.CreateCertificate(rand.Reader, &t, is.cert, leaf.Public(), is.key)
	if err != nil {
		return built{}, err
	}
	b := built{der: final, issuer: is}
	if !precert {
		return b, nil
	}
	parsed, err := x509.ParseCertificate(final)
	if err != nil {
		return built{}, err
	}
	b.tbs = parsed.RawTBSCertificate
	p := t
	p.ExtraExtensions = append(append([]pkix.Extension{}, t.ExtraExtensions...), pkix.Extension{Id: oidPoison, Critical: true, Value: []byte{0x05, 0x00}})
	b.pre, err = x509.CreateCertificate(rand.Reader, &p, is.cert, leaf.Public(), is.key)
	return b, err
}
