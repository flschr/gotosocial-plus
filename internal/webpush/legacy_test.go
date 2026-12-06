// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	webpushgo "github.com/SherClockHolmes/webpush-go"
	"github.com/stretchr/testify/require"
)

// decryptLikeIceCubes is a direct port of Ice Cubes' NotificationService.decrypt
// (IceCubesNotifications/NotificationServiceSupport.swift). It is deliberately
// written without reusing the production helpers, so it checks the format
// against the client's implementation rather than against itself.
func decryptLikeIceCubes(payload, salt, auth []byte, clientPrivate *ecdh.PrivateKey, serverPublic []byte) ([]byte, error) {
	serverKey, err := ecdh.P256().NewPublicKey(serverPublic)
	if err != nil {
		return nil, err
	}
	sharedSecret, err := clientPrivate.ECDH(serverKey)
	if err != nil {
		return nil, err
	}

	keyMaterial, err := hkdf.Key(sha256.New, sharedSecret, auth, "Content-Encoding: auth\x00", 32)
	if err != nil {
		return nil, err
	}

	info := func(kind string) string {
		b := []byte("Content-Encoding: " + kind)
		b = append(b, 0)
		b = append(b, "P-256"...)
		b = append(b, 0, 0, 65)
		b = append(b, clientPrivate.PublicKey().Bytes()...)
		b = append(b, 0, 65)
		b = append(b, serverPublic...)
		return string(b)
	}

	key, err := hkdf.Key(sha256.New, keyMaterial, salt, info("aesgcm"), 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, keyMaterial, salt, info("nonce"), 12)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return nil, err
	}

	paddingLength := int(plaintext[0])*256 + int(plaintext[1])
	if len(plaintext) < 2+paddingLength {
		return nil, errors.New("invalid padding")
	}
	return plaintext[2+paddingLength:], nil
}

func TestEncryptLegacyDecryptsLikeIceCubes(t *testing.T) {
	clientPrivate, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	require.NoError(t, err)

	payload := []byte(`{"title":"Jürgen favourited your post","body":"Grüße"}`)

	encrypted, err := encryptLegacy(payload, clientPrivate.PublicKey().Bytes(), auth)
	require.NoError(t, err)
	require.Len(t, encrypted.salt, 16)
	require.Len(t, encrypted.serverKey, 65)

	decrypted, err := decryptLikeIceCubes(encrypted.ciphertext, encrypted.salt, auth, clientPrivate, encrypted.serverKey)
	require.NoError(t, err)
	require.Equal(t, payload, decrypted)
}

func TestEncryptLegacyRejectsOversizedPayload(t *testing.T) {
	clientPrivate, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)

	_, err = encryptLegacy(make([]byte, legacyMaxRecordSize), clientPrivate.PublicKey().Bytes(), make([]byte, 16))
	require.Error(t, err)
}

func TestLegacyVAPIDToken(t *testing.T) {
	vapidPrivate, vapidPublic, err := webpushgo.GenerateVAPIDKeys()
	require.NoError(t, err)

	expiration := time.Now().Add(12 * time.Hour).Truncate(time.Second)
	token, err := legacyVAPIDToken(
		"https://relay.example.org/push/device/user@example.org",
		"https://gts.example.org",
		vapidPrivate,
		expiration,
	)
	require.NoError(t, err)

	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)

	b64 := base64.RawURLEncoding

	var claims map[string]any
	claimsJSON, err := b64.DecodeString(parts[1])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(claimsJSON, &claims))
	require.Equal(t, "https://relay.example.org", claims["aud"])
	require.Equal(t, "https://gts.example.org", claims["sub"])
	require.EqualValues(t, expiration.Unix(), claims["exp"])

	// The signature must verify with the VAPID public key the server advertises.
	publicBytes, err := b64.DecodeString(vapidPublic)
	require.NoError(t, err)
	publicKey, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), publicBytes)
	require.NoError(t, err)

	signature, err := b64.DecodeString(parts[2])
	require.NoError(t, err)
	require.Len(t, signature, 64)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(signature[:32])
	s := new(big.Int).SetBytes(signature[32:])
	require.True(t, ecdsa.Verify(publicKey, digest[:], r, s))
}
