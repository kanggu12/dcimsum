package agent

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"hash"
)

// The hashes and ciphers are the protocol's, the weak ones too: old devices have no others.

// User is someone who may read with SNMP version 3. The protocols are named as dcimsum's
// credentials name them. This is the sign-in of RFC 3414, 3826 and 7860, written from those and
// not from the library the reader uses, so that the two check each other.
type User struct {
	Name, Auth, AuthPassword, Priv, PrivPassword string
	// Write lets the user set values (set.go).
	Write bool
}

// hashes are the authentication protocols: the hash, and how much of it goes into a message.
var hashes = map[string]struct {
	new func() hash.Hash
	cut int
}{
	"md5": {md5.New, 12}, "sha": {sha1.New, 12}, "sha224": {sha256.New224, 16}, "sha256": {sha256.New, 24}, "sha384": {sha512.New384, 32}, "sha512": {sha512.New, 48},
}

// localKey makes a password into the key for one agent.
func localKey(h func() hash.Hash, password, engine []byte) []byte {
	s := h()
	// A megabyte of the password, over and over.
	b := bytes.Repeat(password, 1<<20/len(password)+1)[:1<<20]
	s.Write(b)
	ku := s.Sum(nil)
	s.Reset()
	s.Write(ku)
	s.Write(engine)
	s.Write(ku)
	return s.Sum(nil)
}

// privKey is the key to encrypt with. AES with longer keys than the hash gives needs more of it,
// and makers went two ways: aes192 and aes256 add the hash of the key, aes192c and aes256c (Cisco's
// and most others') make a password of it.
func (u *User) privKey(engine []byte) []byte {
	h := hashes[u.Auth].new
	k := localKey(h, []byte(u.PrivPassword), engine)
	need := map[string]int{"des": 16, "aes": 16, "aes192": 24, "aes256": 32, "aes192c": 24, "aes256c": 32}[u.Priv]
	for last := k; len(k) < need; {
		if u.Priv == "aes192c" || u.Priv == "aes256c" {
			last = localKey(h, last, engine)
		} else {
			s := h()
			s.Write(k)
			last = s.Sum(nil)
		}
		k = append(k, last...)
	}
	return k[:need]
}

// sign is the digest of a message whose place for it is zeros.
func (u *User) sign(msg, engine []byte) []byte {
	p := hashes[u.Auth]
	m := hmac.New(p.new, localKey(p.new, []byte(u.AuthPassword), engine))
	m.Write(msg)
	return m.Sum(nil)[:p.cut]
}

// crypt encrypts or decrypts the inside of a message.
func (u *User) crypt(b, engine []byte, boots, now uint32, salt []byte, encrypt bool) []byte {
	if len(salt) != 8 {
		return nil
	}
	k := u.privKey(engine)
	if u.Priv == "des" {
		c, err := des.NewCipher(k[:8])
		if err != nil || !encrypt && len(b)%8 != 0 {
			return nil
		}
		iv := make([]byte, 8)
		for i := range iv {
			iv[i] = k[8+i] ^ salt[i]
		}
		if encrypt {
			b = append(bytes.Clone(b), make([]byte, (8-len(b)%8)%8)...)
			cipher.NewCBCEncrypter(c, iv).CryptBlocks(b, b)
			return b
		}
		out := make([]byte, len(b))
		cipher.NewCBCDecrypter(c, iv).CryptBlocks(out, b)
		return out
	}
	c, err := aes.NewCipher(k)
	if err != nil {
		return nil
	}
	iv := binary.BigEndian.AppendUint32(nil, boots)
	iv = append(binary.BigEndian.AppendUint32(iv, now), salt...)
	// Cipher feedback by hand: each block is mixed with the encrypted one before it.
	out := make([]byte, len(b))
	pad := make([]byte, aes.BlockSize)
	for i := 0; i < len(b); i += aes.BlockSize {
		c.Encrypt(pad, iv)
		n := min(aes.BlockSize, len(b)-i)
		for j := range n {
			out[i+j] = b[i+j] ^ pad[j]
		}
		if n == aes.BlockSize {
			if encrypt {
				iv = out[i : i+n]
			} else {
				iv = b[i : i+n]
			}
		}
	}
	return out
}
