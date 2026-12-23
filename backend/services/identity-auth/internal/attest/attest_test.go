package attest

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"testing"
)

func newDevice(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv, base64.StdEncoding.EncodeToString(pub)
}

func TestSimulatedVerifier_GenuineAttestation_Accepted(t *testing.T) {
	priv, pubB64 := newDevice(t)
	sig := ed25519.Sign(priv, AttestedStatement(PlatformIOS, pubB64))

	got, err := SimulatedVerifier{}.Verify(Attestation{Platform: PlatformIOS, Object: sig, PublicKey: pubB64})
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if base64.StdEncoding.EncodeToString(got) != pubB64 {
		t.Fatal("Verify() returned a different public key than was submitted")
	}
}

func TestSimulatedVerifier_AndroidP256AttestationAccepted(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(der)
	digest := sha256.Sum256(AttestedStatement(PlatformAndroid, pubB64))
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}

	got, err := SimulatedVerifier{}.Verify(Attestation{
		Platform: PlatformAndroid, Object: sig, PublicKey: pubB64,
	})
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if base64.StdEncoding.EncodeToString(got) != pubB64 {
		t.Fatal("Verify() returned a different public key than was submitted")
	}
}

func TestSimulatedVerifier_RejectsForgeries(t *testing.T) {
	priv, pubB64 := newDevice(t)
	_, otherPubB64 := newDevice(t)
	good := ed25519.Sign(priv, AttestedStatement(PlatformIOS, pubB64))

	tests := map[string]Attestation{
		"signed by a different key":      {Platform: PlatformIOS, Object: good, PublicKey: otherPubB64},
		"signature for another platform": {Platform: PlatformAndroid, Object: good, PublicKey: pubB64},
		"garbage signature":              {Platform: PlatformIOS, Object: []byte("not a signature"), PublicKey: pubB64},
		"empty signature":                {Platform: PlatformIOS, Object: nil, PublicKey: pubB64},
		"malformed public key":           {Platform: PlatformIOS, Object: good, PublicKey: "###"},
		"short public key":               {Platform: PlatformIOS, Object: good, PublicKey: base64.StdEncoding.EncodeToString([]byte("short"))},
		"unknown platform":               {Platform: "WINDOWS_PHONE", Object: good, PublicKey: pubB64},
	}
	for name, a := range tests {
		if _, err := (SimulatedVerifier{}).Verify(a); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: Verify() error = %v, want ErrInvalid", name, err)
		}
	}
}
