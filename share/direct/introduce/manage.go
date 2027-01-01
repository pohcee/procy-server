package introduce

import (
	"errors"
	"slices"
	"time"
)

// ManageAudience is the "aud" of tokens with which an application sets up its own tunnels. Tokens for connections have
// another, so that neither is taken for the other.
const ManageAudience = "procy-direct-manage"

// What a ManageClaims token allows ("act").
const (
	ActRead  = "read"
	ActWrite = "write"
	ActKeys  = "keys"
)

// ManageClaims are what Procy reads of an application's token.
type ManageClaims struct {
	Audience string `json:"aud"`
	// Issuer is the application's ID.
	Issuer string `json:"iss"`
	// Device is what the request names, its ID or name; empty with ActKeys.
	Device  string `json:"device"`
	Act     string `json:"act"`
	Issued  int64  `json:"iat"`
	Expires int64  `json:"exp"`
}

// VerifyManage checks an application's token for a request about device that needs act.
func (k Keys) VerifyManage(token, application, device, act string, now time.Time) (*ManageClaims, error) {
	var c ManageClaims
	if err := k.open(token, &c); err != nil {
		return nil, err
	}
	allowed := []string{act}
	if act == ActRead {
		allowed = append(allowed, ActWrite)
	}
	switch {
	case c.Audience != ManageAudience:
		return nil, errors.New("the token is for something else")
	case c.Issuer != application:
		return nil, errors.New("the token is from another application")
	case c.Device != device:
		return nil, errors.New("the token is for another device")
	case !slices.Contains(allowed, c.Act):
		return nil, errors.New("the token allows something else")
	}
	return &c, times(c.Expires, now)
}
