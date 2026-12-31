package direct

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
)

const maxOffer = 512 << 10

// OfferRequest is the body of POST /v1/offer.
type OfferRequest struct {
	Token  string   `json:"token"`
	Offers []string `json:"offers"`
}

// OfferResponse is its answer.
type OfferResponse struct {
	Connection string   `json:"connection"`
	Answers    []string `json:"answers"`
}

// MinSecret is the least length of the secret that the programs on the device share.
const MinSecret = 32

// API is the service's HTTP interface for programs on the same device; listen on a loopback address only. Every request
// needs "Authorization: Bearer <secret>" with Config.Secret.
//
//	POST   /v1/offer                 OfferRequest → OfferResponse
//	GET    /v1/identity              → {"fingerprint": "AB:…"}
//	GET    /v1/connections              → {"connections": [Status]}
//	DELETE /v1/connections/{id}         → 204, or 404
//	DELETE /v1/connections?all=true     → {"ended": 5}
//
// Errors are an Error as JSON. Web pages can't use it: a request with an Origin, or for a host that isn't a loopback
// address, is refused.
func (s *Service) API() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/offer", func(w http.ResponseWriter, r *http.Request) {
		var req OfferRequest
		if !readJSON(w, r, &req) {
			return
		}
		answers, id, err := s.Answer(r.Context(), req.Token, req.Offers)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, OfferResponse{id, answers})
	})
	mux.HandleFunc("GET /v1/identity", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"fingerprint": s.Fingerprint()})
	})
	mux.HandleFunc("GET /v1/connections", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"connections": s.Sessions()})
	})
	mux.HandleFunc("DELETE /v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !s.End(r.PathValue("id")) {
			writeError(w, &Error{CodeNotFound, "no such connection"})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /v1/connections", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "true" {
			writeError(w, &Error{CodeBadRequest, "say all=true, or name a connection"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"ended": s.EndAll()})
	})
	want := sha256.Sum256([]byte("Bearer " + s.cfg.Secret))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if r.Header.Get("Origin") != "" || !loopbackHost(r.Host) || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			writeJSON(w, http.StatusUnauthorized, &Error{CodeDenied, "for programs on this device that know the secret"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		writeError(w, &Error{CodeBadRequest, "send application/json"})
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxOffer)).Decode(v); err != nil {
		writeError(w, &Error{CodeBadRequest, "the request can't be read"})
		return false
	}
	return true
}

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func writeError(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{CodeUnavailable, err.Error()}
	}
	status := map[string]int{
		CodeRefused: http.StatusForbidden, CodeUnavailable: http.StatusBadGateway, CodeBusy: http.StatusServiceUnavailable,
		CodeBadRequest: http.StatusBadRequest, CodeNotFound: http.StatusNotFound, CodeClosed: http.StatusServiceUnavailable,
	}[e.Code]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, e)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
