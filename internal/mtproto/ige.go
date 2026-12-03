package mtproto

// AESIGE encrypts or decrypts data (a multiple of 16 bytes) with AES-256 in IGE mode.
// iv is 32 bytes. It is shared with the secret chat layer.
func AESIGE(key, iv, data []byte, encrypt bool) ([]byte, error) {
	return aesIGE(key, iv, data, encrypt)
}

// SHA1Sum hashes the concatenation of parts with SHA-1.
func SHA1Sum(parts ...[]byte) []byte { return sha1sum(parts...) }
