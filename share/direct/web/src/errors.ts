/**
 * Why something failed. From the device or on the way there:
 * - refused: the token isn't good
 * - busy: too many browsers, or too many streams
 * - rate_limited: too many attempts; retryAfter says how long to wait
 * - unavailable: the program on the device can't be reached, or broke the stream off
 * - offline: the device isn't connected to Procy
 * - not_set_up: it has no direct tunnel, or the tunnel is off
 * - update_needed: its Procy client is too old
 * - refused_by_device: its own configuration doesn't allow it
 * - idle, closed: the device ended the connection
 * - relay_only: connections to this device go through Procy's server, not directly; the client does that by itself when it may
 * - bad_request: something that can't be used
 * From the client:
 * - no_direct_connection: the networks don't allow one; use another way. `detail` says more
 * - unsupported: this browser has no WebRTC, or it is turned off
 * - wrong_device: the answer isn't from the expected device
 * - signaling: the introducing server can't be reached, or the page's origin may not ask it
 * - lost: the connection broke
 * - cancelled: by this side
 */
export type Code =
	| 'refused' | 'busy' | 'rate_limited' | 'unavailable' | 'offline' | 'idle' | 'closed' | 'bad_request'
	| 'not_set_up' | 'update_needed' | 'refused_by_device' | 'relay_only' | 'unsupported'
	| 'no_direct_connection' | 'wrong_device' | 'signaling' | 'lost' | 'cancelled';

/**
 * What probably keeps the two apart, as far as can be told: UDP is blocked in the browser's network, in the device's, in
 * both; or neither, and their routers don't let them find each other (a forwarded UDP port at the device helps).
 */
export type Detail = 'browser_udp' | 'device_udp' | 'both_udp' | 'no_path';

export class DirectError extends Error {
	constructor(readonly code: Code, message?: string, /** Seconds, with rate_limited. */ readonly retryAfter?: number,
		/** With no_direct_connection. */ readonly detail?: Detail) {
		super(message ?? code);
		this.name = 'DirectError';
	}
}
