package api_test

import (
	"crypto/rand"
	"encoding/hex"
)

// embedSecret is a made-up secret for the embedded mode's tests, new on
// every run: nothing that looks like a real one is written in the code.
var embedSecret = func() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "test-" + hex.EncodeToString(b)
}()
