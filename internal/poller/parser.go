// Does:  Frames a certificate out of an RFC 6962 leaf, and parses one into the names that pass the hostname rule.
// Holds: A length prefix over domain.MaxCertDERBytes is refused before any slice or allocation sized by it.

package poller

import (
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

func ParseCertDomains(der []byte) ([]string, *x509.Certificate, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("parsing x509 certificate: %w", err)
	}
	return uniqueDomains(cert), cert, nil
}

func extractCertFromLeaf(leafInput []byte) ([]byte, error) {
	if len(leafInput) < 15 {
		return nil, fmt.Errorf("leaf input too short: %d bytes", len(leafInput))
	}

	// Why: An RFC 6962 section 3.4 leaf puts version (1 byte), leaf type (1) and timestamp (8) before the entry type.
	entryType := binary.BigEndian.Uint16(leafInput[10:12])

	switch entryType {
	case 0:
		return readOpaqueDER(leafInput, 12, "x509_entry cert")

	case 1:
		// Why: An RFC 6962 section 3.2 PreCert puts a 32-byte issuer_key_hash before the TBSCertificate.
		if len(leafInput) < 12+32+3 {
			return nil, errors.New("precert_entry too short")
		}
		tbsBytes, err := readOpaqueDER(leafInput, 12+32, "precert TBS")
		if err != nil {
			return nil, err
		}
		return wrapTBSCertificate(tbsBytes)

	default:
		return nil, fmt.Errorf("unknown entry type: %d", entryType)
	}
}

func readOpaqueDER(buf []byte, lenOffset int, label string) ([]byte, error) {
	if len(buf) < lenOffset+3 {
		return nil, fmt.Errorf("%s too short", label)
	}
	n := int(buf[lenOffset])<<16 | int(buf[lenOffset+1])<<8 | int(buf[lenOffset+2])
	if n > domain.MaxCertDERBytes {
		return nil, fmt.Errorf("%s too large: %d bytes", label, n)
	}
	start := lenOffset + 3
	if len(buf) < start+n {
		return nil, fmt.Errorf("%s truncated: need %d, have %d", label, start+n, len(buf))
	}
	return buf[start : start+n], nil
}

func wrapTBSCertificate(tbs []byte) ([]byte, error) {
	// Why: crypto/x509 refuses a certificate whose outer signature algorithm differs from the one in its TBSCertificate.
	algBytes, err := extractTBSSignatureAlgorithm(tbs)
	if err != nil {
		return nil, fmt.Errorf("extracting TBS signature algorithm: %w", err)
	}

	// Why: ParseCertificate never checks the signature, so an empty BIT STRING stands in for it.
	sigBytes, err := asn1.Marshal(asn1.BitString{Bytes: []byte{}, BitLength: 0})
	if err != nil {
		return nil, fmt.Errorf("marshaling dummy signature: %w", err)
	}

	// Why: The cap sits at the allocation so static analysis sees it, though readOpaqueDER already bounds tbs.
	allocSize := len(tbs) + len(algBytes) + len(sigBytes)
	if allocSize > 2*domain.MaxCertDERBytes {
		return nil, fmt.Errorf("certificate wrapper too large: %d bytes", allocSize)
	}

	inner := make([]byte, 0, allocSize)
	inner = append(inner, tbs...)
	inner = append(inner, algBytes...)
	inner = append(inner, sigBytes...)

	outer := asn1.RawValue{
		Class:      asn1.ClassUniversal,
		Tag:        asn1.TagSequence,
		IsCompound: true,
		Bytes:      inner,
	}

	result, err := asn1.Marshal(outer)
	if err != nil {
		return nil, fmt.Errorf("marshaling certificate wrapper: %w", err)
	}

	return result, nil
}

func extractTBSSignatureAlgorithm(tbs []byte) ([]byte, error) {
	seq, err := unmarshalSequence(tbs, "TBSCertificate")
	if err != nil {
		return nil, err
	}

	rest := seq.Bytes

	var first asn1.RawValue
	remaining, err := asn1.Unmarshal(rest, &first)
	if err != nil {
		return nil, fmt.Errorf("parsing first TBS element: %w", err)
	}
	if first.Class == asn1.ClassContextSpecific && first.Tag == 0 {
		rest = remaining
	}

	var serial asn1.RawValue
	rest, err = asn1.Unmarshal(rest, &serial)
	if err != nil {
		return nil, fmt.Errorf("parsing serialNumber: %w", err)
	}

	sigAlg, err := unmarshalSequence(rest, "signature AlgorithmIdentifier")
	if err != nil {
		return nil, err
	}
	return sigAlg.FullBytes, nil
}

func unmarshalSequence(b []byte, name string) (asn1.RawValue, error) {
	var seq asn1.RawValue
	if _, err := asn1.Unmarshal(b, &seq); err != nil {
		return seq, fmt.Errorf("parsing %s sequence: %w", name, err)
	}
	if seq.Tag != asn1.TagSequence || !seq.IsCompound {
		return seq, fmt.Errorf("%s is not a SEQUENCE", name)
	}
	return seq, nil
}

// Does:  Gives the subject CN and the DNS names that pass the hostname rule, in their normalized form, each once.
func uniqueDomains(cert *x509.Certificate) []string {
	seen := make(map[string]struct{})
	var domains []string
	add := func(raw string) {
		name, ok := domainutil.NormalizeHostname(raw)
		if !ok {
			return
		}
		if _, dup := seen[name]; !dup {
			seen[name] = struct{}{}
			domains = append(domains, name)
		}
	}

	add(cert.Subject.CommonName)
	for _, san := range cert.DNSNames {
		add(san)
	}
	return domains
}
