// Package auth derives 2G/3G/4G authentication vectors for the SIGMA HLR.
//
// The derivation below is a lab-grade HMAC-SHA256 construction with the same
// shape as Milenage (RAND/XRES/AUTN/CK/IK/KASME). It is deterministic given a
// subscriber key and RAND, which keeps lab tests reproducible. Production
// deployments should swap Derive for a FIPS-validated Milenage/COMP128
// implementation.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"

	"github.com/org/sigma/internal/proto"
)

// Key holds the subscriber authentication material.
type Key struct {
	KI  []byte
	OPC []byte
	AMF []byte
}

// Validate checks the key lengths (Ki 16 bytes, OPc 16 bytes, AMF 2 bytes).
func (k Key) Validate() error {
	if len(k.KI) != 16 {
		return fmt.Errorf("auth: Ki must be 16 bytes, got %d", len(k.KI))
	}
	if len(k.OPC) != 16 {
		return fmt.Errorf("auth: OPc must be 16 bytes, got %d", len(k.OPC))
	}
	if len(k.AMF) != 0 && len(k.AMF) != 2 {
		return fmt.Errorf("auth: AMF must be 2 bytes, got %d", len(k.AMF))
	}
	return nil
}

// Generator produces authentication vectors and tracks the SQN per IMSI.
type Generator struct {
	mu  sync.Mutex
	seq map[string]uint64
}

// NewGenerator creates a vector generator.
func NewGenerator() *Generator {
	return &Generator{seq: make(map[string]uint64)}
}

// NextSQN returns the next sequence number for a subscriber.
func (g *Generator) NextSQN(imsi string) uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq[imsi]++
	return g.seq[imsi]
}

// SetSQN seeds the sequence number for a subscriber (e.g. after a restart).
func (g *Generator) SetSQN(imsi string, sqn uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if sqn > g.seq[imsi] {
		g.seq[imsi] = sqn
	}
}

// Vectors generates count vectors of the requested type: EUTRAN, UTRAN or
// GERAN. An empty type defaults to EUTRAN.
func (g *Generator) Vectors(key Key, imsi string, count int, vectorType string) ([]proto.AuthVector, error) {
	if err := key.Validate(); err != nil {
		return nil, err
	}
	if count <= 0 {
		return nil, errors.New("auth: count must be positive")
	}
	if count > 16 {
		return nil, errors.New("auth: at most 16 vectors per request")
	}
	if vectorType == "" {
		vectorType = "EUTRAN"
	}
	out := make([]proto.AuthVector, 0, count)
	for i := 0; i < count; i++ {
		sqn := g.NextSQN(imsi)
		v, err := deriveOne(key, sqn, vectorType)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func deriveOne(key Key, sqn uint64, vectorType string) (proto.AuthVector, error) {
	randBytes := make([]byte, 16)
	if _, err := rand.Read(randBytes); err != nil {
		// Fall back to a deterministic RAND so the node keeps serving.
		sum := hmacSum(key.KI, key.OPC, sqnBytes(sqn), []byte("rand"))
		copy(randBytes, sum[:16])
	}
	amf := key.AMF
	if len(amf) == 0 {
		amf = []byte{0x80, 0x00}
	}
	base := append(append(append([]byte{}, key.OPC...), randBytes...), sqnBytes(sqn)...)

	mac := hmacSum(key.KI, base, amf, []byte("mac-a"))
	autn := make([]byte, 0, 16)
	autn = append(autn, sqnBytes(sqn)...)
	autn = append(autn, amf...)
	autn = append(autn, mac[:8]...)

	v := proto.AuthVector{
		Type: vectorType,
		RAND: randBytes,
		AUTN: autn,
	}
	switch vectorType {
	case "EUTRAN":
		xres := hmacSum(key.KI, base, []byte("xres"))
		kasme := hmacSum(key.KI, base, autn, []byte("kasme"))
		v.XRES = append([]byte(nil), xres[:8]...)
		v.KASME = append([]byte(nil), kasme...)
	case "UTRAN":
		xres := hmacSum(key.KI, base, []byte("xres"))
		ck := hmacSum(key.KI, base, []byte("ck"))
		ik := hmacSum(key.KI, base, []byte("ik"))
		v.XRES = append([]byte(nil), xres[:8]...)
		v.CK = append([]byte(nil), ck[:16]...)
		v.IK = append([]byte(nil), ik[:16]...)
	case "GERAN":
		sres := hmacSum(key.KI, base, []byte("sres"))
		kc := hmacSum(key.KI, base, []byte("kc"))
		v.SRES = append([]byte(nil), sres[:4]...)
		v.Kc = append([]byte(nil), kc[:8]...)
	default:
		return proto.AuthVector{}, fmt.Errorf("auth: unsupported vector type %q", vectorType)
	}
	return v, nil
}

func sqnBytes(sqn uint64) []byte {
	out := make([]byte, 6)
	for i := 5; i >= 0; i-- {
		out[i] = byte(sqn)
		sqn >>= 8
	}
	return out
}

func hmacSum(ki []byte, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, ki)
	for _, part := range parts {
		mac.Write(part)
	}
	return mac.Sum(nil)
}

// DeriveKeys derives a lab Ki/OPc/AMF triple from an IMSI. This is used when
// a subscriber is provisioned without explicit keys.
func DeriveKeys(imsi string, secret []byte) Key {
	ki := hmacSum(secret, []byte("ki:"+imsi))
	opc := hmacSum(secret, []byte("opc:"+imsi))
	return Key{
		KI:  append([]byte(nil), ki[:16]...),
		OPC: append([]byte(nil), opc[:16]...),
		AMF: []byte{0x80, 0x00},
	}
}
