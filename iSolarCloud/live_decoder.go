package iSolarCloud

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"strings"
	"unicode/utf8"
)

func liveBase64(s string) ([]byte, error) {
	if strings.ContainsAny(s, "\r\n") || (strings.ContainsAny(s, "-_") && strings.ContainsAny(s, "+/")) {
		return nil, errLive
	}
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	if strings.Contains(s, "=") {
		return base64.StdEncoding.Strict().DecodeString(s)
	}
	return base64.RawStdEncoding.Strict().DecodeString(s)
}
func livePublicKey(s string) *rsa.PublicKey {
	var der []byte
	if block, _ := pem.Decode([]byte(s)); block != nil {
		der = block.Bytes
	} else {
		der, _ = liveBase64(s)
	}
	k, _ := x509.ParsePKIXPublicKey(der)
	pub, _ := k.(*rsa.PublicKey)
	if pub == nil {
		pub, _ = x509.ParsePKCS1PublicKey(der)
	}
	if pub == nil || pub.Size() < 64 || pub.Size() > 512 || pub.E < 3 || pub.E%2 == 0 {
		return nil
	}
	return pub
}

// Legacy vendor framing, not a substitute for server authentication by TLS.
func unpackLive(payload []byte, pub *rsa.PublicKey) []byte {
	if pub == nil || len(payload) == 0 || len(payload) > 2<<20 {
		return nil
	}
	raw, err := liveBase64(string(payload))
	size := pub.Size()
	if err != nil || len(raw) == 0 || len(raw)%size != 0 || len(raw)/size > 128 {
		return nil
	}
	exponent := big.NewInt(int64(pub.E))
	b := make([]byte, size)
	var plain []byte
	for len(raw) > 0 {
		n := new(big.Int).SetBytes(raw[:size])
		raw = raw[size:]
		if n.Cmp(pub.N) >= 0 {
			return nil
		}
		n.Exp(n, exponent, pub.N).FillBytes(b)
		if b[0] != 0 || b[1] != 1 {
			return nil
		}
		j := 2
		for j < size && b[j] == 255 {
			j++
		}
		if j < 10 || j >= size-1 || b[j] != 0 {
			return nil
		}
		plain = append(plain, b[j+1:]...)
	}
	if !utf8.Valid(plain) {
		return nil
	}
	return plain
}
