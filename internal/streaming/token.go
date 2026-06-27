package streaming

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// signedToken format: "<id>.<expiresUnix>.<hmacHex>" where the HMAC covers
// "<kind>:<id>:<expiresUnix>" keyed by the server secret. ids are UUIDs (no
// dots) so the dot-split is unambiguous.

func signToken(secret, kind, id string, expires time.Time) string {
	exp := expires.Unix()
	mac := tokenMAC(secret, kind, id, exp)
	return fmt.Sprintf("%s.%d.%s", id, exp, mac)
}

func verifyToken(secret, kind, token string) (id string, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", false
	}
	id = parts[0]
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", false
	}
	if time.Now().Unix() > exp {
		return "", false // expired
	}
	expected := tokenMAC(secret, kind, id, exp)
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return "", false
	}
	return id, true
}

func tokenMAC(secret, kind, id string, exp int64) string {
	h := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(h, "%s:%s:%d", kind, id, exp)
	return hex.EncodeToString(h.Sum(nil))
}
