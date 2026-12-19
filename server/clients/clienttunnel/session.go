package clienttunnel

import (
	"errors"
	"io"
)

// SessionRequest asks for a person's connection to Host:Port through the device: encrypted to the device
// (a procy-connect channel, share/session) when the device and the request allow it, else a plain stream as
// OpenStream, unless EndToEnd.
type SessionRequest struct {
	StreamRequest        // host, port, scheme, the person's address
	Username      string `json:"username"`      // the person, for the activity and the device's log
	PersonKey     string `json:"person_key"`    // the person key's fingerprint, SHA256:…; "" → plain only
	EndToEnd      bool   `json:"end_to_end"`    // refuse plain: ErrDeviceOld
	ConnectionID  string `json:"connection_id"` // the activity record's key
}

// Session is a person's connection through a device. Its JSON, without the stream, goes between nodes.
type Session struct {
	io.ReadWriteCloser `json:"-"`
	Encrypted          bool   `json:"encrypted"`  // encrypted from the person's computer to the device
	DeviceKey          string `json:"device_key"` // the device key's fingerprint, when Encrypted
	Reason             string `json:"reason"`     // why not Encrypted: one of the Reason constants
}

// Reasons of a Session that isn't encrypted to the device.
const (
	ReasonDeviceOld        = "device_old"         // the device's client can't take procy-connect channels
	ReasonDeviceKeyMissing = "device_key_missing" // its client can, but reported no device key
	ReasonNoPersonKey      = "no_person_key"      // the request has no PersonKey
	ReasonNodeOld          = "node_old"           // the node holding the device can't open sessions (set by the caller)
)

// ErrDeviceOld: EndToEnd, and the device can't be reached encrypted to itself.
var ErrDeviceOld = errors.New("the device can't be reached encrypted to itself")
