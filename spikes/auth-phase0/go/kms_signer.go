package authphase0

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/crc32"

	kms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// KMSSigner signs with a Cloud KMS EC_SIGN_P256_SHA256 key version. The
// private key is generated inside KMS and is non-exportable; this process
// only ever sends a SHA-256 digest and receives a DER signature.
//
// NOT exercised against a live KMS key in Phase 0 (no paid resource was
// created). Its output format is covered by the shared signature tests via
// LocalSigner, which returns the same DER encoding.
type KMSSigner struct {
	Client  *kms.KeyManagementClient
	Version string // projects/…/locations/asia-south1/keyRings/…/cryptoKeys/…/cryptoKeyVersions/N
	Kid     string // published kid (we use the version's resource name hash)
	pub     *ecdsa.PublicKey
}

func (k *KMSSigner) KeyID() string             { return k.Kid }
func (k *KMSSigner) Public() *ecdsa.PublicKey { return k.pub }

// LoadPublic fetches and caches the public key once at start-up (it is
// published in our JWKS).
func (k *KMSSigner) LoadPublic(ctx context.Context) error {
	res, err := k.Client.GetPublicKey(ctx, &kmspb.GetPublicKeyRequest{Name: k.Version})
	if err != nil {
		return err
	}
	if res.Algorithm != kmspb.CryptoKeyVersion_EC_SIGN_P256_SHA256 {
		return fmt.Errorf("kms: key algorithm %v, want EC_SIGN_P256_SHA256", res.Algorithm)
	}
	block, _ := pem.Decode([]byte(res.Pem))
	if block == nil {
		return errors.New("kms: bad public key PEM")
	}
	pk, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	ec, ok := pk.(*ecdsa.PublicKey)
	if !ok {
		return errors.New("kms: not an EC key")
	}
	k.pub = ec
	return nil
}

func (k *KMSSigner) SignDigest(ctx context.Context, digest []byte) ([]byte, error) {
	crc := int64(crc32.Checksum(digest, crc32.MakeTable(crc32.Castagnoli)))
	res, err := k.Client.AsymmetricSign(ctx, &kmspb.AsymmetricSignRequest{
		Name:         k.Version,
		Digest:       &kmspb.Digest{Digest: &kmspb.Digest_Sha256{Sha256: digest}},
		DigestCrc32C: wrapperspbInt64(crc),
	})
	if err != nil {
		return nil, err
	}
	// Integrity checks recommended by Cloud KMS.
	if !res.VerifiedDigestCrc32C || res.Name != k.Version ||
		int64(crc32.Checksum(res.Signature, crc32.MakeTable(crc32.Castagnoli))) != res.SignatureCrc32C.GetValue() {
		return nil, errors.New("kms: response integrity check failed")
	}
	return res.Signature, nil
}

func wrapperspbInt64(v int64) *wrapperspb.Int64Value { return wrapperspb.Int64(v) }
