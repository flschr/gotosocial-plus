// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Legacy Web Push encryption ("aesgcm"), as described by
// draft-ietf-webpush-encryption-04 and draft-ietf-webpush-vapid-01.
//
// Mastodon still sends this format to every subscription that does not
// request the RFC 8291 standard, and some clients (e.g. Ice Cubes) can only
// decrypt this format. Unlike aes128gcm, the salt and the server's public key
// travel in the Encryption and Crypto-Key headers instead of the body.

// legacyMaxRecordSize is the default aesgcm record size. Payloads are sent as
// a single record, so the padded plaintext plus the GCM tag must fit in it.
const legacyMaxRecordSize = 4096

// legacyEncrypted holds an aesgcm-encrypted payload and the values
// that must be sent alongside it in the request headers.
type legacyEncrypted struct {
	ciphertext []byte
	salt       []byte
	serverKey  []byte // uncompressed P-256 public key of the ephemeral server key
}

// encryptLegacy encrypts payload for the subscription keys using aesgcm.
// clientPublicKey is the subscription's p256dh key, authSecret its auth secret.
func encryptLegacy(payload []byte, clientPublicKey []byte, authSecret []byte) (*legacyEncrypted, error) {
	clientKey, err := ecdh.P256().NewPublicKey(clientPublicKey)
	if err != nil {
		return nil, fmt.Errorf("invalid p256dh key: %w", err)
	}

	serverPrivate, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	serverPublic := serverPrivate.PublicKey().Bytes()

	sharedSecret, err := serverPrivate.ECDH(clientKey)
	if err != nil {
		return nil, err
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}

	// IKM = HKDF(auth, ECDH secret, "Content-Encoding: auth\0").
	ikm, err := hkdf.Key(sha256.New, sharedSecret, authSecret, "Content-Encoding: auth\x00", 32)
	if err != nil {
		return nil, err
	}

	// Context = "P-256\0" || len(client) || client || len(server) || server.
	keyContext := legacyKeyContext(clientPublicKey, serverPublic)

	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aesgcm\x00"+keyContext, 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00"+keyContext, 12)
	if err != nil {
		return nil, err
	}

	// Single record: 2-byte big-endian padding length (no padding) + payload.
	plaintext := make([]byte, 2, 2+len(payload))
	plaintext = append(plaintext, payload...)
	if len(plaintext)+16 > legacyMaxRecordSize {
		return nil, fmt.Errorf("payload too large for aesgcm record: %d bytes", len(payload))
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	return &legacyEncrypted{
		ciphertext: gcm.Seal(nil, nonce, plaintext, nil),
		salt:       salt,
		serverKey:  serverPublic,
	}, nil
}

// legacyKeyContext builds the aesgcm key derivation context for P-256.
func legacyKeyContext(clientPublicKey, serverPublicKey []byte) string {
	var b bytes.Buffer
	b.WriteString("P-256\x00")
	_ = binary.Write(&b, binary.BigEndian, uint16(len(clientPublicKey)))
	b.Write(clientPublicKey)
	_ = binary.Write(&b, binary.BigEndian, uint16(len(serverPublicKey)))
	b.Write(serverPublicKey)
	return b.String()
}

// sendLegacy encrypts payload with aesgcm and posts it to the subscription
// endpoint with the pre-RFC VAPID headers (Authorization: WebPush, Crypto-Key).
func sendLegacy(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	p256dh string,
	auth string,
	subscriber string,
	vapidPublicKey string,
	vapidPrivateKey string,
	ttl time.Duration,
	payload []byte,
) (*http.Response, error) {
	clientPublicKey, err := decodeBase64Any(p256dh)
	if err != nil {
		return nil, fmt.Errorf("decoding p256dh: %w", err)
	}
	authSecret, err := decodeBase64Any(auth)
	if err != nil {
		return nil, fmt.Errorf("decoding auth: %w", err)
	}

	encrypted, err := encryptLegacy(payload, clientPublicKey, authSecret)
	if err != nil {
		return nil, err
	}

	jwt, err := legacyVAPIDToken(endpoint, subscriber, vapidPrivateKey, time.Now().Add(12*time.Hour))
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encrypted.ciphertext))
	if err != nil {
		return nil, err
	}

	b64 := base64.RawURLEncoding
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aesgcm")
	req.Header.Set("Encryption", "salt="+b64.EncodeToString(encrypted.salt))
	req.Header.Set("Crypto-Key", "dh="+b64.EncodeToString(encrypted.serverKey)+";p256ecdsa="+vapidPublicKey)
	req.Header.Set("Authorization", "WebPush "+jwt)
	req.Header.Set("TTL", strconv.Itoa(int(ttl.Seconds())))

	return client.Do(req)
}

// legacyVAPIDToken creates the ES256-signed VAPID JWT for the endpoint's origin.
func legacyVAPIDToken(endpoint, subscriber, vapidPrivateKey string, expiration time.Time) (string, error) {
	endpointURL, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}

	if !strings.HasPrefix(subscriber, "https:") && !strings.HasPrefix(subscriber, "mailto:") {
		subscriber = "mailto:" + subscriber
	}

	privateKeyBytes, err := decodeBase64Any(vapidPrivateKey)
	if err != nil {
		return "", fmt.Errorf("decoding VAPID private key: %w", err)
	}
	privateKey, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), privateKeyBytes)
	if err != nil {
		return "", fmt.Errorf("parsing VAPID private key: %w", err)
	}

	header, err := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"aud": endpointURL.Scheme + "://" + endpointURL.Host,
		"exp": expiration.Unix(),
		"sub": subscriber,
	})
	if err != nil {
		return "", err
	}

	b64 := base64.RawURLEncoding
	signingInput := b64.EncodeToString(header) + "." + b64.EncodeToString(claims)

	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, privateKey, digest[:])
	if err != nil {
		return "", err
	}

	// JWS ES256 signatures are the fixed-width concatenation r || s.
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])

	return signingInput + "." + b64.EncodeToString(signature), nil
}

// decodeBase64Any decodes standard or URL-safe Base64, with or without padding.
func decodeBase64Any(value string) ([]byte, error) {
	for _, encoding := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	} {
		if b, err := encoding.DecodeString(value); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("not valid Base64")
}
