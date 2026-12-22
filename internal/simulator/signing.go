package simulator

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"
)

// SignWebhook signs the exact raw bytes that will be transmitted. Callers must
// not marshal the body again after signing.
func SignWebhook(secret string, body []byte, now time.Time) string {
	t := strconv.FormatInt(now.Unix(), 10)
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write([]byte(t))
	_, _ = h.Write([]byte("."))
	_, _ = h.Write(body)
	return fmt.Sprintf("t=%s,v1=%s", t, hex.EncodeToString(h.Sum(nil)))
}
