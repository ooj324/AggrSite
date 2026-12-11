package handler

import (
	"crypto/subtle"
	"metapi/aggrsite/config"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxFailedAuthAttempts = 5
	authLockoutDuration   = 10 * time.Minute
)

var (
	failedAuthAttempts = make(map[string]int)
	lockoutTime        = make(map[string]time.Time)
	authMu             sync.Mutex
)

// tokenMatches reports whether the supplied token equals the configured admin
// token in constant time.
func tokenMatches(token string) bool {
	if token == "" || config.C.AuthToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(config.C.AuthToken)) == 1
}

func clientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if colon := strings.LastIndex(ip, ":"); colon != -1 {
		ip = ip[:colon]
	}
	return ip
}

// authenticateToken applies the per-IP lockout and token check atomically so
// public login probes and protected routes share one limit, including concurrent
// requests.
func authenticateToken(ip, token string) (authorized, lockedOut bool) {
	authMu.Lock()
	defer authMu.Unlock()

	if lockout, exists := lockoutTime[ip]; exists {
		if time.Now().Before(lockout) {
			return false, true
		}
		delete(lockoutTime, ip)
		delete(failedAuthAttempts, ip)
	}

	if !tokenMatches(token) {
		failedAuthAttempts[ip]++
		if failedAuthAttempts[ip] >= maxFailedAuthAttempts {
			lockoutTime[ip] = time.Now().Add(authLockoutDuration)
		}
		return false, false
	}

	delete(failedAuthAttempts, ip)
	delete(lockoutTime, ip)
	return true, false
}

func rejectLockedOutRequest(w http.ResponseWriter) {
	fail(w, http.StatusTooManyRequests, "Too many failed attempts. Please try again later.")
}

func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		token = strings.TrimPrefix(token, "Bearer ")
		token = strings.TrimSpace(token)
		if token == "" {
			token = r.URL.Query().Get("token")
		}

		authorized, lockedOut := authenticateToken(clientIP(r), token)
		if lockedOut {
			rejectLockedOutRequest(w)
			return
		}
		if !authorized {
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
