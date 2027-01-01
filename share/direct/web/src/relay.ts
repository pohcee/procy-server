import { DirectError, type Code } from './errors';
import type { Wire } from './stream';

// A session through Procy's server (PROTOCOL.md, "Through Procy"): the same streams over one WebSocket, encrypted between this
// browser and the device. The server passes on what it can't read.

const TEXT = 1, BINARY = 2, CLOSE = 3, HEAD = 5;
const enc = new TextEncoder(), dec = new TextDecoder();

type Bytes = Uint8Array<ArrayBuffer>;

/** This browser's key for a connection through the server; a token names its fingerprint. */
export interface RelayKey { pair: CryptoKeyPair; raw: Bytes; fingerprint: string }

export async function relayKey(): Promise<RelayKey> {
	const pair = await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, false, ['deriveBits']);
	const raw = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey));
	return { pair, raw, fingerprint: hex(await sha256(raw)) };
}

async function sha256(b: Bytes): Promise<Bytes> { return new Uint8Array(await crypto.subtle.digest('SHA-256', b)); }

function hex(b: Bytes) { return Array.from(b, (x) => x.toString(16).padStart(2, '0').toUpperCase()).join(':'); }

function concat(...all: Bytes[]): Bytes {
	const out = new Uint8Array(all.reduce((n, b) => n + b.length, 0));
	let off = 0;
	for (const b of all) { out.set(b, off); off += b.length; }
	return out;
}

function toBase64(b: Bytes) { return btoa(String.fromCharCode(...b)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); }

function fromBase64(s: string): Bytes {
	return Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
}

// In front of every uncompressed P-256 key in a certificate.
const SPKI = Uint8Array.of(0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d,
	0x03, 0x01, 0x07, 0x03, 0x42, 0x00, 0x04);

/** The key in a certificate whose fingerprint is the expected one: then all of it is the device's own. */
function certKey(cert: Bytes): Bytes {
	for (let i = 0; i + SPKI.length + 64 <= cert.length; i++) {
		if (SPKI.every((b, n) => cert[i + n] === b)) return cert.slice(i, i + SPKI.length + 64);
	}
	throw new DirectError('bad_request', 'the device has another kind of key');
}

function nonce(n: number): Bytes {
	const b = new Uint8Array(12);
	new DataView(b.buffer).setBigUint64(4, BigInt(n));
	return b;
}

/** What the device says first. */
interface Answer { cert?: string; key?: string; sig?: string; code?: Code; message?: string }

/** One connection through the server. */
export class Relay {
	open = false;
	private over = false;
	private wires = new Map<number, Wire>();
	private next = 1;
	private sealing!: CryptoKey;
	private opening!: CryptoKey;
	private outN = 0;
	private inN = 0;
	private out: Promise<unknown> = Promise.resolve();
	private in: Promise<unknown> = Promise.resolve();
	private sent = 0;
	private received = 0;
	private opened!: () => void;
	private failed!: (e: DirectError) => void;

	constructor(private ws: WebSocket, private closed: (code?: Code) => void) { ws.binaryType = 'arraybuffer'; }

	get streams() { return this.wires.size; }

	/** Connects to the device with this fingerprint; '' takes any, for a test that Procy itself introduces. */
	async connect(key: RelayKey, token: string, device: string, timeout: number): Promise<void> {
		const ws = this.ws;
		const ready = new Promise<void>((res, rej) => { this.opened = res; this.failed = rej; });
		ready.catch(() => {});
		const timer = setTimeout(() => this.end(new DirectError('signaling', 'no answer in time')), timeout);
		ws.onclose = () => this.end(new DirectError(this.open ? 'lost' : 'signaling', 'the connection through the server broke'));
		try {
			const first = new Promise<string>((res) => { ws.onmessage = (e) => res(e.data as string); });
			const begin = () => ws.send(JSON.stringify({ token, key: toBase64(key.raw) }));
			if (ws.readyState === WebSocket.OPEN) begin();
			else ws.onopen = begin;
			const a = JSON.parse(await Promise.race([first, ready.then(() => '{}')])) as Answer;
			if (!a.cert || !a.key || !a.sig) throw new DirectError(a.code ?? 'signaling', a.message);
			// the device says hello at once: nothing may get lost until the keys are there
			const early: ArrayBuffer[] = [];
			ws.onmessage = (e) => early.push(e.data as ArrayBuffer);
			const cert = fromBase64(a.cert), theirs = fromBase64(a.key);
			if (device && hex(await sha256(cert)) !== device) throw new DirectError('wrong_device', 'the answer is from another device');
			const transcript = await sha256(concat(enc.encode('procy-direct-relay/1\n'), key.raw, theirs, await sha256(enc.encode(token)), await sha256(cert)));
			const signer = await crypto.subtle.importKey('spki', certKey(cert), { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']);
			if (!await crypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, signer, fromBase64(a.sig), transcript)) {
				throw new DirectError('wrong_device', 'the answer isn’t signed by the device');
			}
			const pub = await crypto.subtle.importKey('raw', theirs, { name: 'ECDH', namedCurve: 'P-256' }, false, []);
			const shared = await crypto.subtle.importKey('raw', await crypto.subtle.deriveBits({ name: 'ECDH', public: pub }, key.pair.privateKey, 256), 'HKDF', false, ['deriveKey']);
			const derive = (info: string, use: KeyUsage) => crypto.subtle.deriveKey({ name: 'HKDF', hash: 'SHA-256', salt: transcript, info: enc.encode(info) },
				shared, { name: 'AES-GCM', length: 256 }, false, [use]);
			this.sealing = await derive('to device', 'encrypt');
			this.opening = await derive('to browser', 'decrypt');
			ws.onmessage = (e) => this.got(e.data as ArrayBuffer);
			for (const b of early) this.got(b);
			this.send(0, TEXT, enc.encode('{}')); // proves this browser's key; the device says hello then
			await ready;
		} catch (e) {
			this.end(e instanceof DirectError ? e : new DirectError('signaling', String(e)));
			throw e;
		} finally {
			clearTimeout(timer);
		}
	}

	wire(): Wire {
		const id = this.next++;
		const w: Wire = {
			send: (m) => this.send(id, typeof m === 'string' ? TEXT : BINARY, typeof m === 'string' ? enc.encode(m) : new Uint8Array(m)),
			close: () => { if (this.wires.delete(id)) this.send(id, CLOSE, new Uint8Array()); },
			onmessage: () => {}, onclose: () => {},
		};
		this.wires.set(id, w);
		return w;
	}

	close(code?: Code) { this.end(new DirectError(code ?? 'cancelled'), code); }

	async stats() { return { open: this.open, streams: this.streams, way: 'relay' as const, path: 'relay', sent: this.sent, received: this.received }; }

	private send(stream: number, kind: number, data: Bytes) {
		if (this.over) return;
		const plain = new Uint8Array(HEAD + data.length);
		new DataView(plain.buffer).setUint32(0, stream);
		plain[4] = kind;
		plain.set(data, HEAD);
		const sealed = crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce(this.outN++) }, this.sealing, plain);
		this.out = this.out.then(() => sealed).then((b) => {
			this.sent += b.byteLength;
			if (!this.over) this.ws.send(b);
		}).catch(() => this.end(new DirectError('lost')));
	}

	private got(b: ArrayBuffer) {
		this.received += b.byteLength;
		const plain = crypto.subtle.decrypt({ name: 'AES-GCM', iv: nonce(this.inN++) }, this.opening, b);
		plain.catch(() => {}); // it is looked at below
		this.in = this.in.then(() => plain).then((p) => this.take(p)).catch(() => this.end(new DirectError('lost')));
	}

	private take(p: ArrayBuffer) {
		if (this.over) return;
		const v = new DataView(p), id = v.getUint32(0), kind = v.getUint8(4);
		const text = kind === TEXT ? dec.decode(new Uint8Array(p, HEAD)) : '';
		if (id === 0) {
			const m = JSON.parse(text || '{}') as { hello?: number; error?: Code };
			if (m.hello === 1) { this.open = true; this.opened(); }
			if (m.error) this.end(new DirectError(m.error), m.error);
			return;
		}
		const w = this.wires.get(id);
		if (kind === CLOSE) { this.wires.delete(id); w?.onclose(); } else w?.onmessage(kind === TEXT ? text : p.slice(HEAD));
	}

	private end(e: DirectError, code: Code | undefined = e.code) {
		if (this.over) return;
		this.over = true;
		this.open = false;
		this.failed(e);
		this.ws.onclose = null;
		this.ws.close();
		for (const w of this.wires.values()) w.onclose();
		this.wires.clear();
		this.closed(code);
	}
}
