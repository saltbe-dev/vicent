package embed

import (
	"crypto/rand"
	"encoding/hex"
)

// secret is a made-up secret for these tests, new on every run: nothing
// that looks like a real one is written in the code.
var secret = func() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "test-" + hex.EncodeToString(b)
}()
