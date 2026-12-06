package utils

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
)

const KeyBits = 3072

// GenerateRSAKeyPairFiles generates RSA public-private key pair and saves both private and public keys to local files in dirPath, returns key pair file paths.
func GenerateRSAKeyPairFiles(dirPath string) (string, string, error) {
	privateKey, publicKey, err := generateRSAKeyPair()
	if err != nil {
		return "", "", err
	}

	// Convert keys to PEM format
	privateKeyPEM := privateKeyToPEM(privateKey)
	publicKeyPEM, err := publicKeyToPEM(publicKey)
	if err != nil {
		return "", "", err
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return "", "", err
	}

	// Define file paths
	privateKeyPath := filepath.Join(dirPath, "private_key.pem")
	publicKeyPath := filepath.Join(dirPath, "public_key.pem")

	// Write private key to file
	if err := os.WriteFile(privateKeyPath, privateKeyPEM, 0600); err != nil {
		return "", "", err
	}

	// Write public key to file
	if err := os.WriteFile(publicKeyPath, publicKeyPEM, 0644); err != nil {
		return "", "", err
	}

	return privateKeyPath, publicKeyPath, nil
}

// generateRSAKeyPair generates RSA public-private key pair.
func generateRSAKeyPair() (*rsa.PrivateKey, *rsa.PublicKey, error) {
	privateKey, err := rsa.GenerateKey(rand.Reader, KeyBits)
	if err != nil {
		return nil, nil, err
	}

	publicKey := &privateKey.PublicKey

	return privateKey, publicKey, nil
}

// privateKeyToPEM converts private key to PEM format.
func privateKeyToPEM(key *rsa.PrivateKey) []byte {
	// Convert private key to PKCS#1 ASN.1 DER format
	privateKeyBytes := x509.MarshalPKCS1PrivateKey(key)

	privateKeyPEM := &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: privateKeyBytes,
	}

	return pem.EncodeToMemory(privateKeyPEM)
}

// publicKeyToPEM converts public key to PEM format.
func publicKeyToPEM(key *rsa.PublicKey) ([]byte, error) {
	// Convert public key to PKIX ASN.1 DER format
	publicKeyBytes, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return nil, err
	}

	publicKeyPEM := &pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: publicKeyBytes,
	}

	return pem.EncodeToMemory(publicKeyPEM), nil
}
