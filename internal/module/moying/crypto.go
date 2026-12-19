// Package moying implements the device channel used by the existing Android
// client: engine.io v3 text frames over WebSocket with AES-128-ECB payloads.
package moying

import (
	"crypto/aes"
	"encoding/base64"
	"errors"
)

const aesKey = "0623U25KTT3YO8P9"

// Encrypt mirrors the client's AES/ECB/PKCS5Padding + Base64(NO_WRAP).
func Encrypt(plain []byte) string {
	block, err := aes.NewCipher([]byte(aesKey))
	if err != nil {
		return ""
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	buf := make([]byte, len(plain)+pad)
	copy(buf, plain)
	for i := len(plain); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	out := make([]byte, len(buf))
	for i := 0; i < len(buf); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], buf[i:i+aes.BlockSize])
	}
	return base64.StdEncoding.EncodeToString(out)
}

// Decrypt mirrors the client's decrypt(): Base64 → AES/ECB/PKCS5 unpad.
func Decrypt(b64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return nil, errors.New("bad ciphertext")
	}
	block, err := aes.NewCipher([]byte(aesKey))
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += aes.BlockSize {
		block.Decrypt(out[i:i+aes.BlockSize], raw[i:i+aes.BlockSize])
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > aes.BlockSize {
		return nil, errors.New("bad padding")
	}
	return out[:len(out)-pad], nil
}
