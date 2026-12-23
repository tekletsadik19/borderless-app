// Package attest verifies that a device really holds the private half
// of the key it is registering, which is what device binding rests on.
package attest

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
)

// Platforms the API accepts, matching identity.v1.DeviceAttestation.
const (
	PlatformIOS     = "IOS_APP_ATTEST"
	PlatformAndroid = "ANDROID_PLAY_INTEGRITY"
)

// ErrInvalid is returned for any attestation that fails verification.
// Callers must not distinguish causes to the client.
var ErrInvalid = errors.New("attest: invalid attestation")

// Attestation is what a device submits when registering.
type Attestation struct {
	Platform  string
	Object    []byte // platform attestation blob (simulated: an Ed25519 signature)
	PublicKey string // base64 device public key
}

// Verifier validates an Attestation and returns the device's public key.
type Verifier interface {
	Verify(a Attestation) ([]byte, error)
}

// SimulatedVerifier stands in for Apple App Attest and Google Play
// Integrity, which need real Apple/Google credentials and apps that
// don't exist yet. It checks proof of possession only: the attestation
// object must be an Ed25519 signature, made with the private key
// matching the submitted public key, over a fixed statement binding
// the platform and key. A forged or mismatched attestation fails; a
// genuine but non-hardware-backed key passes, which is exactly the
// guarantee the simulator can and cannot give.
//
// It must never be wired in outside development — main.go enforces that.
type SimulatedVerifier struct{}

// AttestedStatement is the byte string a simulated device signs.
func AttestedStatement(platform, publicKeyB64 string) []byte {
	sum := sha256.Sum256([]byte("borderless-dev-attestation-v1:" + platform + ":" + publicKeyB64))
	return sum[:]
}

// Verify implements Verifier.
func (SimulatedVerifier) Verify(a Attestation) ([]byte, error) {
	if a.Platform != PlatformIOS && a.Platform != PlatformAndroid {
		return nil, fmt.Errorf("%w: unknown platform", ErrInvalid)
	}
	raw, err := base64.StdEncoding.DecodeString(a.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed public key", ErrInvalid)
	}
	if a.Platform == PlatformAndroid {
		key, err := x509.ParsePKIXPublicKey(raw)
		pub, ok := key.(*ecdsa.PublicKey)
		if err != nil || !ok || pub.Curve.Params().Name != "P-256" {
			return nil, fmt.Errorf("%w: malformed Android public key", ErrInvalid)
		}
		digest := sha256.Sum256(AttestedStatement(a.Platform, a.PublicKey))
		if !ecdsa.VerifyASN1(pub, digest[:], a.Object) {
			return nil, fmt.Errorf("%w: signature does not match key", ErrInvalid)
		}
		return raw, nil
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: malformed public key", ErrInvalid)
	}
	pub := ed25519.PublicKey(raw)
	if !ed25519.Verify(pub, AttestedStatement(a.Platform, a.PublicKey), a.Object) {
		return nil, fmt.Errorf("%w: signature does not match key", ErrInvalid)
	}
	return pub, nil
}
