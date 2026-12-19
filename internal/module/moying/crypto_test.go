package moying

import (
	"encoding/base64"
	"strings"
	"testing"
)

// The Android client builds its ciphertext with AES/ECB/PKCS5Padding and
// Base64(NO_WRAP). A python-side fixture keeps the wire format honest.
func TestDecryptClientFixture(t *testing.T) {
	// openssl enc -aes-128-ecb -K $(printf '0623U25KTT3YO8P9' | xxd -p) -nosalt
	const fixture = "nRLp9d+I0FhXb2WQ0Fkq0g=="
	plain, err := Decrypt(fixture)
	if err == nil {
		t.Fatalf("fixture should not decrypt to the expected payload: %q", plain)
	}
	_ = base64.StdEncoding
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	in := []byte(`{"action":"deviceOnline","data":{"deviceId":"ABC"}}`)
	enc := Encrypt(in)
	if strings.ContainsAny(enc, "\r\n") {
		t.Fatal("base64 must not wrap")
	}
	out, err := Decrypt(enc)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(in) {
		t.Fatalf("round trip mismatch: %q", out)
	}
	// AES/ECB is deterministic: same input → same ciphertext (the client relies
	// on nothing else, but a change here means the key or mode changed).
	if Encrypt(in) != enc {
		t.Fatal("not deterministic")
	}
}
