package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
)

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// SimulatedScanner allows a short list of image and audio types, checks the
// file's own signature against the claimed type, and rejects the EICAR test
// file. It stands in for a real antivirus (ClamAV or a cloud scanner), which
// production needs before it accepts uploads (README).
type SimulatedScanner struct{}

var eicar = []byte(`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`)

// Scan implements Scanner.
func (SimulatedScanner) Scan(_ context.Context, contentType string, data []byte) (bool, string, error) {
	if bytes.Contains(data, eicar) {
		return false, "malware signature", nil
	}
	sig := map[string][]byte{
		"image/jpeg": {0xFF, 0xD8, 0xFF},
		"image/png":  {0x89, 'P', 'N', 'G'},
	}
	if want, ok := sig[contentType]; ok {
		if !bytes.HasPrefix(data, want) {
			return false, "file does not match its type", nil
		}
		return true, "", nil
	}
	switch contentType {
	case "audio/mp4", "audio/aac", "audio/mpeg", "audio/x-m4a", "image/heic":
		return true, "", nil
	}
	return false, "type not allowed", nil
}
