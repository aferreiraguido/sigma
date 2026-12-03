package auth

import (
	"bytes"
	"testing"
)

func testKey() Key {
	return DeriveKeys("123456789012345", []byte("sigma-lab-secret"))
}

func TestDeriveKeys(t *testing.T) {
	k := testKey()
	if err := k.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	other := DeriveKeys("123456789012346", []byte("sigma-lab-secret"))
	if bytes.Equal(k.KI, other.KI) {
		t.Fatal("different IMSIs must derive different Ki")
	}
}

func TestVectors(t *testing.T) {
	g := NewGenerator()
	key := testKey()
	for _, vt := range []string{"EUTRAN", "UTRAN", "GERAN"} {
		vectors, err := g.Vectors(key, "123456789012345", 3, vt)
		if err != nil {
			t.Fatalf("%s: %v", vt, err)
		}
		if len(vectors) != 3 {
			t.Fatalf("%s: got %d vectors", vt, len(vectors))
		}
		seen := map[string]bool{}
		for _, v := range vectors {
			if len(v.RAND) != 16 || len(v.AUTN) != 16 {
				t.Fatalf("%s: bad rand/autn lengths %d/%d", vt, len(v.RAND), len(v.AUTN))
			}
			key := string(v.RAND)
			if seen[key] {
				t.Fatalf("%s: duplicate RAND", vt)
			}
			seen[key] = true
			switch vt {
			case "EUTRAN":
				if len(v.XRES) != 8 || len(v.KASME) != 32 {
					t.Fatalf("EUTRAN: bad lengths")
				}
			case "UTRAN":
				if len(v.XRES) != 8 || len(v.CK) != 16 || len(v.IK) != 16 {
					t.Fatalf("UTRAN: bad lengths")
				}
			case "GERAN":
				if len(v.SRES) != 4 || len(v.Kc) != 8 {
					t.Fatalf("GERAN: bad lengths")
				}
			}
		}
	}
}

func TestInvalidInputs(t *testing.T) {
	g := NewGenerator()
	if _, err := g.Vectors(Key{}, "1", 1, "EUTRAN"); err == nil {
		t.Fatal("expected key validation error")
	}
	if _, err := g.Vectors(testKey(), "1", 0, "EUTRAN"); err == nil {
		t.Fatal("expected count error")
	}
	if _, err := g.Vectors(testKey(), "1", 1, "UNKNOWN"); err == nil {
		t.Fatal("expected vector type error")
	}
}

func TestSQNMonotonic(t *testing.T) {
	g := NewGenerator()
	g.SetSQN("123", 10)
	if got := g.NextSQN("123"); got != 11 {
		t.Fatalf("next sqn = %d, want 11", got)
	}
	g.SetSQN("123", 5)
	if got := g.NextSQN("123"); got != 12 {
		t.Fatalf("next sqn = %d, want 12", got)
	}
}
