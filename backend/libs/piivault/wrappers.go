package piivault

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"hash/crc32"

	kms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/googleapis/gax-go/v2"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// LocalWrapper wraps data keys with a 32-byte key held in process. It is
// for local development and tests only: production uses KMSWrapper so the
// key-encryption key never leaves the HSM-backed key service.
type LocalWrapper struct {
	key  []byte
	name string
}

// NewLocalWrapper returns a LocalWrapper for a 32-byte key.
func NewLocalWrapper(name string, key []byte) (*LocalWrapper, error) {
	if len(key) != 32 {
		return nil, errors.New("piivault: local key must be 32 bytes")
	}
	return &LocalWrapper{key: append([]byte(nil), key...), name: name}, nil
}

// Name implements KeyWrapper.
func (w *LocalWrapper) Name() string { return w.name }

// Wrap implements KeyWrapper.
func (w *LocalWrapper) Wrap(_ context.Context, dek []byte) ([]byte, error) {
	aead, err := gcm(w.key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, dek, []byte("piivault:dek")), nil
}

// Unwrap implements KeyWrapper.
func (w *LocalWrapper) Unwrap(_ context.Context, wrapped []byte) ([]byte, error) {
	aead, err := gcm(w.key)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(wrapped) < ns {
		return nil, errors.New("piivault: wrapped key too short")
	}
	return aead.Open(nil, wrapped[:ns], wrapped[ns:], []byte("piivault:dek"))
}

// KMSClient is the part of the Cloud KMS client the wrapper uses
// (*kms.KeyManagementClient satisfies it).
type KMSClient interface {
	Encrypt(ctx context.Context, req *kmspb.EncryptRequest, opts ...gax.CallOption) (*kmspb.EncryptResponse, error)
	Decrypt(ctx context.Context, req *kmspb.DecryptRequest, opts ...gax.CallOption) (*kmspb.DecryptResponse, error)
}

// KMSWrapper wraps data keys with a Cloud KMS symmetric key
// (projects/…/locations/…/keyRings/…/cryptoKeys/…). Rotating that key in
// KMS is transparent: Decrypt finds the version that encrypted each DEK.
// Requests and responses are integrity-checked with CRC32C, as Google
// recommends for KMS.
type KMSWrapper struct {
	Client  KMSClient
	KeyName string
}

// NewKMSWrapper creates a production wrapper backed by Cloud KMS. The caller
// should close the returned wrapper when the service exits.
func NewKMSWrapper(ctx context.Context, keyName string) (*KMSWrapper, error) {
	if keyName == "" {
		return nil, errors.New("piivault: KMS key name is required")
	}
	client, err := kms.NewKeyManagementClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("piivault: create KMS client: %w", err)
	}
	return &KMSWrapper{Client: client, KeyName: keyName}, nil
}

// Close releases the underlying Cloud KMS client. Test doubles that do not
// own a client remain valid and simply need no cleanup.
func (w *KMSWrapper) Close() error {
	if client, ok := w.Client.(interface{ Close() error }); ok {
		return client.Close()
	}
	return nil
}

// Name implements KeyWrapper.
func (w *KMSWrapper) Name() string { return w.KeyName }

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func crc(b []byte) int64 { return int64(crc32.Checksum(b, castagnoli)) }

var kmsAAD = []byte("piivault:dek")

// Wrap implements KeyWrapper.
func (w *KMSWrapper) Wrap(ctx context.Context, dek []byte) ([]byte, error) {
	res, err := w.Client.Encrypt(ctx, &kmspb.EncryptRequest{
		Name: w.KeyName, Plaintext: dek, PlaintextCrc32C: wrapperspb.Int64(crc(dek)),
		AdditionalAuthenticatedData: kmsAAD, AdditionalAuthenticatedDataCrc32C: wrapperspb.Int64(crc(kmsAAD)),
	})
	if err != nil {
		return nil, fmt.Errorf("piivault: kms encrypt: %w", err)
	}
	if !res.GetVerifiedPlaintextCrc32C() || !res.GetVerifiedAdditionalAuthenticatedDataCrc32C() ||
		res.GetCiphertextCrc32C().GetValue() != crc(res.GetCiphertext()) {
		return nil, errors.New("piivault: kms encrypt integrity check failed")
	}
	return res.GetCiphertext(), nil
}

// Unwrap implements KeyWrapper.
func (w *KMSWrapper) Unwrap(ctx context.Context, wrapped []byte) ([]byte, error) {
	res, err := w.Client.Decrypt(ctx, &kmspb.DecryptRequest{
		Name: w.KeyName, Ciphertext: wrapped, CiphertextCrc32C: wrapperspb.Int64(crc(wrapped)),
		AdditionalAuthenticatedData: kmsAAD, AdditionalAuthenticatedDataCrc32C: wrapperspb.Int64(crc(kmsAAD)),
	})
	if err != nil {
		return nil, fmt.Errorf("piivault: kms decrypt: %w", err)
	}
	if res.GetPlaintextCrc32C().GetValue() != crc(res.GetPlaintext()) {
		return nil, errors.New("piivault: kms decrypt integrity check failed")
	}
	return res.GetPlaintext(), nil
}
