package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const launchLifetime = 60 * time.Second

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

type desktopLogins struct {
	mu             sync.Mutex
	used, sessions map[string]int64
}

func (d *desktopLogins) valid(token string) bool {
	if d == nil || !strings.HasPrefix(token, "hkd_") {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sessions[domain.KeyHash(token)] > time.Now().Unix()
}

func (d *desktopLogins) redeem(key, origin, proof string) string {
	fields := strings.Split(proof, ".")
	if len(fields) != 3 || len(fields[1]) != 64 {
		return ""
	}
	expires, err := strconv.ParseInt(fields[0], 10, 64)
	now := time.Now().Unix()
	if err != nil || expires <= now || expires > now+int64(launchLifetime/time.Second) {
		return ""
	}
	expected := desktopSignature(key, origin, fields[0]+"."+fields[1])
	if !hmac.Equal([]byte(expected), []byte(fields[2])) {
		return ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.used == nil {
		d.used = map[string]int64{}
		d.sessions = map[string]int64{}
	}
	for _, entries := range []map[string]int64{d.used, d.sessions} {
		for id, end := range entries {
			if end <= now {
				delete(entries, id)
			}
		}
	}
	if d.used[expected] != 0 {
		return ""
	}
	d.used[expected] = expires
	token := domain.NewKey("hkd_")
	d.sessions[domain.KeyHash(token)] = time.Now().Add(12 * time.Hour).Unix()
	return token
}

func (d *desktopLogins) handler(key string) http.HandlerFunc {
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
		token := d.redeem(key, origin, input.Proof)
		if token == "" {
			denied(w)
			return
		}
		writeJSON(w, 200, map[string]string{"token": token})
	}
}
