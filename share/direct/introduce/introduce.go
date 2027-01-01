// Package introduce is what whoever introduces a browser to a device needs (../PROTOCOL.md): the request with the offers,
// the token, and the message that carries both to a device that is connected to Procy. It uses the standard library only.
package introduce

import (
	"encoding/json"
	"errors"
	"strings"
)

const (
	// DeviceVersion is what a Procy client has to report at least for the server to send it RequestType: it takes offers.
	DeviceVersion = 1
	// RequestType is the request from the Procy server to a client that carries an OfferRequest; the answer is an Answer.
	RequestType = "direct_offer"
	// MaxOffers is how many connections one browser may open for a session.
	MaxOffers = 8
	// MaxRequest is the most bytes of an OfferRequest as JSON.
	MaxRequest = 200 << 10
)

// OfferRequest is the body of POST /v1/offer.
type OfferRequest struct {
	Token  string   `json:"token"`
	Offers []string `json:"offers"`
	// Test is for a connection that only shows whether one can be made. Only the Procy server says so to a device, for
	// somebody who may set up its tunnels; Token is empty then.
	Test bool `json:"test,omitempty"`
}

// OfferResponse is its answer.
type OfferResponse struct {
	Connection string   `json:"connection"`
	Answers    []string `json:"answers"`
	// Unlikely is added by the server: the device wasn't reached directly lately, so a browser that may go through the
	// server waits less.
	Unlikely bool `json:"unlikely,omitempty"`
}

// Answer is a device's answer to RequestType: that of its procy-direct, an OfferResponse or an error with its code.
type Answer struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// NormalFingerprint is a SHA-256 fingerprint as this package writes it, "AB:CD:…", also from "sha-256 ab:cd:…" as in SDP.
func NormalFingerprint(s string) string {
	s, _ = cutPrefixFold(strings.TrimSpace(s), "sha-256 ")
	return strings.ToUpper(strings.TrimSpace(s))
}

// OfferFingerprint is the one fingerprint in the offers. Offers with several keys are refused: a token could be bound
// to another one than a connection uses.
func OfferFingerprint(offers []string) (string, error) {
	fp := ""
	for _, sdp := range offers {
		found := false
		for line := range strings.Lines(sdp) {
			v, ok := cutPrefixFold(strings.TrimSpace(line), "a=fingerprint:")
			if !ok {
				continue
			}
			if v, ok = cutPrefixFold(v, "sha-256 "); !ok {
				return "", errors.New("the offer's key fingerprint isn't SHA-256")
			}
			v = NormalFingerprint(v)
			if fp != "" && fp != v {
				return "", errors.New("the offers have more than one key")
			}
			fp, found = v, true
		}
		if !found {
			return "", errors.New("the offer has no key fingerprint")
		}
	}
	return fp, nil
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return s, false
}
