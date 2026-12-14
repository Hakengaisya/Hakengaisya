package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const (
	launchLifetime  = 60 * time.Second
	sessionLifetime = 12 * time.Hour
	// clockSlack keeps sessions valid when the system clock is corrected backwards.
	clockSlack = 10 * time.Minute
)

func desktopSignature(key, origin, challenge string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("Hakengaisya desktop login\n" + origin + "\n" + challenge))
	return hex.EncodeToString(mac.Sum(nil))
}

// DesktopURL works for both a fresh and an already-running local Hub.
// The browser receives only a short-lived, single-use proof.
func DesktopURL(origin, key string) string {
	if key == "" {
		return origin
	}
	challenge := strconv.FormatInt(time.Now().Add(launchLifetime).Unix(), 10) + "." + domain.NewKey("")
	return origin + "/#launch=" + challenge + "." + desktopSignature(key, origin, challenge)
}

// desktopLogins redeems single-use launch proofs. The session tokens they return are signed
// with the owner key, so an open tab keeps working when the Hub restarts for an update.
type desktopLogins struct {
	key  string
	mu   sync.Mutex
	used map[string]int64
}

func sessionSignature(key, body string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("Hakengaisya desktop session\n" + body))
	return hex.EncodeToString(mac.Sum(nil))
}

// A session token is hkd_ + 16 hex digits of expiry + 32 hex digits of nonce + 64 hex digits of signature.
func (d *desktopLogins) session(expires int64) string {
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	body := fmt.Sprintf("%016x", expires) + hex.EncodeToString(nonce)
	return "hkd_" + body + sessionSignature(d.key, body)
}

func (d *desktopLogins) valid(token string) bool {
	body, ok := strings.CutPrefix(token, "hkd_")
	if d == nil || d.key == "" || !ok || len(body) != 16+32+64 {
		return false
	}
	expires, err := strconv.ParseInt(body[:16], 16, 64)
	now := time.Now().Unix()
	if err != nil || expires <= now || expires > now+int64((sessionLifetime+clockSlack)/time.Second) {
		return false
	}
	return hmac.Equal([]byte(sessionSignature(d.key, body[:48])), []byte(body[48:]))
}

func (d *desktopLogins) redeem(origin, proof string) string {
	fields := strings.Split(proof, ".")
	if len(fields) != 3 || len(fields[1]) != 64 {
		return ""
	}
	expires, err := strconv.ParseInt(fields[0], 10, 64)
	now := time.Now().Unix()
	if err != nil || expires <= now || expires > now+int64(launchLifetime/time.Second) {
		return ""
	}
	expected := desktopSignature(d.key, origin, fields[0]+"."+fields[1])
	if !hmac.Equal([]byte(expected), []byte(fields[2])) {
		return ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.used == nil {
		d.used = map[string]int64{}
	}
	for id, end := range d.used {
		if end <= now {
			delete(d.used, id)
		}
	}
	if d.used[expected] != 0 {
		return ""
	}
	d.used[expected] = expires
	return d.session(time.Now().Add(sessionLifetime).Unix())
}

func (d *desktopLogins) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		origin := "http://" + r.Host
		if !isLoopbackHost(r.Host) || !isLoopbackHost(r.RemoteAddr) || r.Header.Get("Origin") != origin {
			denied(w)
			return
		}
		var input struct {
			Proof string `json:"proof"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 512)
		if decodeJSON(r, &input) != nil {
			denied(w)
			return
		}
		token := d.redeem(origin, input.Proof)
		if token == "" {
			denied(w)
			return
		}
		writeJSON(w, 200, map[string]string{"token": token})
	}
}
