package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"io"
)

// GenerateKey creates a random 256-bit AES key.
func GenerateKey() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	return key, nil
}

// Encrypt encrypts data using AES-256-GCM.
func Encrypt(plaintext, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new gcm: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// Decrypt decrypts data encrypted with AES-256-GCM.
func Decrypt(ciphertext, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new gcm: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce, ct := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}
	return plaintext, nil
}

// EncryptStream encrypts from reader to writer using AES-256-GCM in chunks.
func EncryptStream(dst io.Writer, src io.Reader, key []byte, chunkSize int) error {
	buf := make([]byte, chunkSize)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			encrypted, encErr := Encrypt(buf[:n], key)
			if encErr != nil {
				return encErr
			}
			// Write length prefix (4 bytes big-endian) + encrypted chunk.
			length := uint32(len(encrypted))
			header := []byte{byte(length >> 24), byte(length >> 16), byte(length >> 8), byte(length)}
			if _, wErr := dst.Write(header); wErr != nil {
				return wErr
			}
			if _, wErr := dst.Write(encrypted); wErr != nil {
				return wErr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// DecryptStream decrypts from reader to writer using AES-256-GCM in chunks.
func DecryptStream(dst io.Writer, src io.Reader, key []byte) error {
	header := make([]byte, 4)
	for {
		if _, err := io.ReadFull(src, header); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return nil
			}
			return err
		}
		length := uint32(header[0])<<24 | uint32(header[1])<<16 | uint32(header[2])<<8 | uint32(header[3])
		encrypted := make([]byte, length)
		if _, err := io.ReadFull(src, encrypted); err != nil {
			return fmt.Errorf("read chunk: %w", err)
		}
		plaintext, err := Decrypt(encrypted, key)
		if err != nil {
			return err
		}
		if _, err := dst.Write(plaintext); err != nil {
			return err
		}
	}
}
