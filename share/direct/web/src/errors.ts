/**
 * Why something failed. From the device or on the way there:
 * - refused: the token isn't good
 * - busy: too many browsers, or too many streams
 * - rate_limited: too many attempts; retryAfter says how long to wait
 * - unavailable: the program on the device can't be reached, or broke the stream off
 * - offline: the device isn't connected to Procy
 * - idle, closed: the device ended the connection
 * - bad_request: something that can't be used
 * From the client:
 * - no_direct_connection: the networks don't allow one; use another way
 * - wrong_device: the answer isn't from the expected device
 * - signaling: the introducing server can't be reached
 * - lost: the connection broke
 * - cancelled: by this side
 */
export type Code =
	| 'refused' | 'busy' | 'rate_limited' | 'unavailable' | 'offline' | 'idle' | 'closed' | 'bad_request'
	| 'no_direct_connection' | 'wrong_device' | 'signaling' | 'lost' | 'cancelled';

export class DirectError extends Error {
	constructor(readonly code: Code, message?: string, /** Seconds, with rate_limited. */ readonly retryAfter?: number) {
		super(message ?? code);
		this.name = 'DirectError';
	}
}
