package jwt

import (
	"crypto/mldsa"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This file imports crypto/mldsa, which only exists in Go 1.27 and later. That is
// intentional: the ML-DSA tests fail to compile on an older toolchain rather than
// skipping silently, so a build of a toolchain where go-jose's ML-DSA support is
// stubbed out cannot report green (see OSSM-17295).

func TestAllowedSignatureAlgorithmsIncludeMLDSA(t *testing.T) {
	assert.Contains(t, AllowedSignatureAlgorithms, jose.MLDSA44)
	assert.Contains(t, AllowedSignatureAlgorithms, jose.MLDSA65)
	assert.Contains(t, AllowedSignatureAlgorithms, jose.MLDSA87)
}

func TestParseSignedAcceptsMLDSA(t *testing.T) {
	for _, tc := range []struct {
		alg    jose.SignatureAlgorithm
		params mldsa.Parameters
	}{
		{alg: jose.MLDSA44, params: mldsa.MLDSA44()},
		{alg: jose.MLDSA65, params: mldsa.MLDSA65()},
		{alg: jose.MLDSA87, params: mldsa.MLDSA87()},
	} {
		t.Run(string(tc.alg), func(t *testing.T) {
			priv, err := mldsa.GenerateKey(tc.params)
			require.NoError(t, err, "Cannot generate ML-DSA key")

			// Wrapping the private key in a JWK with a KeyID makes the signer
			// emit the kid header, which the OpenID flow requires on id_tokens.
			signingKey := jose.JSONWebKey{KeyID: "test-mldsa-key", Key: priv}
			signer, err := jose.NewSigner(jose.SigningKey{Algorithm: tc.alg, Key: signingKey}, nil)
			require.NoError(t, err, "Cannot create signer")

			payload, err := json.Marshal(map[string]any{"sub": "jdoe@domain.com"})
			require.NoError(t, err)

			obj, err := signer.Sign(payload)
			require.NoError(t, err, "Cannot sign token")
			token, err := obj.CompactSerialize()
			require.NoError(t, err, "Cannot serialize token")

			// ParseSignedCompact must accept the ML-DSA signed token and expose its headers.
			jws, err := ParseSignedCompact(token)
			require.NoError(t, err, "ParseSignedCompact rejected the ML-DSA token")
			require.Len(t, jws.Signatures, 1)
			assert.Equal(t, string(tc.alg), jws.Signatures[0].Header.Algorithm)
			assert.Equal(t, "test-mldsa-key", jws.Signatures[0].Header.KeyID)

			// ParseSigned (used by the authentication controllers to read tokens from
			// session cookies) must accept it as well.
			parsed, err := ParseSigned(token)
			require.NoError(t, err, "ParseSigned rejected the ML-DSA token")
			require.Len(t, parsed.Headers, 1)
			assert.Equal(t, string(tc.alg), parsed.Headers[0].Algorithm)

			// The signature must verify against the matching key from a JWKS.
			jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{KeyID: "test-mldsa-key", Key: priv.PublicKey()}}}
			require.Len(t, jwks.Keys, 1)
			payload2, err := jws.Verify(&jwks.Keys[0])
			require.NoError(t, err, "The ML-DSA signature did not verify against the matching key")
			assert.JSONEq(t, string(payload), string(payload2))
		})
	}
}

func TestParseSignedRejectsUnsignedAlgNone(t *testing.T) {
	// Hand-craft an unsigned JWT with alg=none. Neither parse wrapper may accept it,
	// regardless of the algorithms in AllowedSignatureAlgorithms.
	header, err := json.Marshal(map[string]any{"alg": "none", "typ": "JWT"})
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{"sub": "jdoe@domain.com"})
	require.NoError(t, err)
	unsignedToken := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + "."

	_, err = ParseSignedCompact(unsignedToken)
	assert.Error(t, err, "ParseSignedCompact must reject an unsigned alg=none token")
	_, err = ParseSigned(unsignedToken)
	assert.Error(t, err, "ParseSigned must reject an unsigned alg=none token")
}
