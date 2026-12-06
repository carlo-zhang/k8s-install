package utils

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
)

func TestGenerateRSAKeyPair(t *testing.T) {
	privateKey, publicKey, err := generateRSAKeyPair()
	if err != nil {
		t.Fatalf("generateRSAKeyPair() failed: %v", err)
	}

	if privateKey == nil {
		t.Error("Private key should not be nil")
		return
	}

	if publicKey == nil {
		t.Error("Public key should not be nil")
		return
	}

	// Verify key size
	if privateKey.Size() != KeyBits/8 {
		t.Errorf("Expected key size %d bytes, got %d", KeyBits/8, privateKey.Size())
	}

	// Verify public key matches private key
	if !privateKey.PublicKey.Equal(publicKey) {
		t.Error("Public key should match private key's public key")
	}
}

func TestPrivateKeyToPEM(t *testing.T) {
	privateKey, _, err := generateRSAKeyPair()
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	pemBytes := privateKeyToPEM(privateKey)
	if len(pemBytes) == 0 {
		t.Error("PEM bytes should not be empty")
	}

	// Verify PEM format
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		t.Error("Failed to decode PEM block")
		return
	}

	if block.Type != "RSA PRIVATE KEY" {
		t.Errorf("Expected PEM type 'RSA PRIVATE KEY', got '%s'", block.Type)
	}

	// Verify we can parse it back
	parsedKey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		t.Errorf("Failed to parse private key from PEM: %v", err)
	}

	if !privateKey.Equal(parsedKey) {
		t.Error("Parsed key should match original key")
	}
}

func TestPublicKeyToPEM(t *testing.T) {
	_, publicKey, err := generateRSAKeyPair()
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	pemBytes, err := publicKeyToPEM(publicKey)
	if err != nil {
		t.Fatalf("publicKeyToPEM() failed: %v", err)
	}

	if len(pemBytes) == 0 {
		t.Error("PEM bytes should not be empty")
	}

	// Verify PEM format
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		t.Error("Failed to decode PEM block")
		return
	}

	if block.Type != "PUBLIC KEY" {
		t.Errorf("Expected PEM type 'PUBLIC KEY', got '%s'", block.Type)
	}

	// Verify we can parse it back
	parsedKeyInterface, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Errorf("Failed to parse public key from PEM: %v", err)
	}

	parsedKey, ok := parsedKeyInterface.(*rsa.PublicKey)
	if !ok {
		t.Error("Parsed key should be RSA public key")
	}

	if !publicKey.Equal(parsedKey) {
		t.Error("Parsed key should match original key")
	}
}

func TestKeyBitsConstant(t *testing.T) {
	if KeyBits != 3072 {
		t.Errorf("Expected KeyBits to be 3072, got %d", KeyBits)
	}

	// Verify generated keys actually use this bit size
	privateKey, _, err := generateRSAKeyPair()
	if err != nil {
		t.Fatalf("Failed to generate key pair: %v", err)
	}

	expectedSize := KeyBits / 8
	if privateKey.Size() != expectedSize {
		t.Errorf("Generated key size %d bytes doesn't match expected %d bytes for %d bits",
			privateKey.Size(), expectedSize, KeyBits)
	}
}

func TestGenerateRSAKeyPairFiles(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := t.TempDir()

	privateKeyPath, publicKeyPath, err := GenerateRSAKeyPairFiles(tempDir)
	if err != nil {
		t.Fatalf("GenerateRSAKeyPairFiles() failed: %v", err)
	}

	// Verify file paths are returned
	if privateKeyPath == "" {
		t.Error("Private key path should not be empty")
	}
	if publicKeyPath == "" {
		t.Error("Public key path should not be empty")
	}

	// Verify files exist
	if _, err := os.Stat(privateKeyPath); os.IsNotExist(err) {
		t.Errorf("Private key file should exist at %s", privateKeyPath)
	}
	if _, err := os.Stat(publicKeyPath); os.IsNotExist(err) {
		t.Errorf("Public key file should exist at %s", publicKeyPath)
	}

	// Verify file contents are valid PEM
	privateKeyBytes, err := os.ReadFile(privateKeyPath)
	if err != nil {
		t.Fatalf("Failed to read private key file: %v", err)
	}
	privateBlock, _ := pem.Decode(privateKeyBytes)
	if privateBlock == nil || privateBlock.Type != "RSA PRIVATE KEY" {
		t.Error("Private key file should contain valid RSA PRIVATE KEY PEM")
	}

	publicKeyBytes, err := os.ReadFile(publicKeyPath)
	if err != nil {
		t.Fatalf("Failed to read public key file: %v", err)
	}
	publicBlock, _ := pem.Decode(publicKeyBytes)
	if publicBlock == nil || publicBlock.Type != "PUBLIC KEY" {
		t.Error("Public key file should contain valid PUBLIC KEY PEM")
	}
}
