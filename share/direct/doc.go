// Package direct opens byte streams from a browser straight to one local port of a device, over WebRTC and without a
// relay (PROTOCOL.md). The device side is here; the browser's is in web/.
//
// The browser's offers come to Service through whoever introduces the two (the Procy client, over API). Service answers
// them, and connects each stream that the browser opens to one address on the device, like a port forward. The program
// there is told which browser it is (Preamble) and decides what it gets.
package direct
