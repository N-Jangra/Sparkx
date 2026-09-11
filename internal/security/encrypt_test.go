package security

import (
	"bytes"
	"testing"
)

func TestEncryptDecrypt(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}

	plaintext := []byte("Hello, SparkX! This is a secret message.")

	encrypted, err := Encrypt(plaintext, key)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(encrypted, plaintext) {
		t.Error("encrypted data should differ from plaintext")
	}

	decrypted, err := Decrypt(encrypted, key)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted, plaintext) {
		t.Errorf("decrypted = %q, want %q", decrypted, plaintext)
	}
}

func TestDecryptWrongKey(t *testing.T) {
	key1, _ := GenerateKey()
	key2, _ := GenerateKey()

	encrypted, err := Encrypt([]byte("secret"), key1)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Decrypt(encrypted, key2)
	if err == nil {
		t.Error("expected decryption to fail with wrong key")
	}
}

func TestEncryptDecryptStream(t *testing.T) {
	key, _ := GenerateKey()
	original := []byte("Stream encryption test with some data to fill a buffer and verify correctness across chunks.")

	var encBuf bytes.Buffer
	if err := EncryptStream(&encBuf, bytes.NewReader(original), key, 32); err != nil {
		t.Fatal(err)
	}

	var decBuf bytes.Buffer
	if err := DecryptStream(&decBuf, &encBuf, key); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decBuf.Bytes(), original) {
		t.Errorf("stream roundtrip failed: got %q, want %q", decBuf.String(), string(original))
	}
}
