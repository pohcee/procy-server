import { DirectError, type Code, type Detail } from './errors';
import { DirectStream, channelWire, join } from './stream';

export { DirectError, type Code, type Detail } from './errors';
export { DirectStream, portStream } from './stream';

/** What the application's server says about a connection. */
export interface Authorization {
	/** The address that takes the browser's offers to the device, such as https://procy.sh/api/v1/direct/connect. */
	url: string;
	/** Signed by the application's server, for one device and for the browser's key only. */
	token: string;
	/** The fingerprint of the device's key, "AB:…", learned from the device and not from the server at `url`. */
	device: string;
}

export interface Options {
	/** Asks the application's server for a connection, for the browser's key with this fingerprint. */
	authorize(o: { fingerprint: string }): Promise<Authorization>;
	/** STUN servers, "stun:host:port". Without any, only devices in the same network are reached. */
	stun?: string[];
	/** How many WebRTC connections, 1 to 8. More are faster over long distances. 4 by default. */
	connections?: number;
	/** The longest that connecting may take once there is an answer, in ms. 10000 by default. */
	timeout?: number;
	/** Takes the offers to the device, instead of a POST to Authorization.url. */
	signal?(a: Authorization, offers: string[]): Promise<string[]>;
}

export interface OpenOptions {
	/** How much may be on its way or waiting to be read, in bytes. 1 MiB by default, 16 MiB at most. */
	window?: number;
	/** The number of the connection to use, from 0. By default the one with the fewest open streams. */
	connection?: number;
}

export interface ConnectionStats {
	open: boolean;
	/** Open streams. */
	streams: number;
	/** Seconds to the device and back. */
	rtt?: number;
	/** Bytes on the wire, with what the connection itself needs. */
	received?: number;
	sent?: number;
	/**
	 * The way that is used: in the same network, "local"; over IPv6; through the UDP port that the site forwards; or through
	 * the outside addresses that STUN found.
	 */
	way?: 'local' | 'ipv6' | 'forwarded' | 'stun';
	/** How the two reach each other: the kinds of the browser's and the device's address, "srflx/prflx". */
	path?: string;
}

/** Whether a direct connection can be made. As JSON it can be kept or sent. */
export interface TestResult {
	ok: boolean;
	/** Why not. */
	reason?: Code;
	detail?: Detail;
	/** The reason in English, for logs. */
	message?: string;
	/** As in ConnectionStats, of the connection that was made. */
	way?: ConnectionStats['way'];
	rtt?: number;
	/** How long it took, in ms. */
	ms: number;
}

/**
 * A direct connection to one local port of a device. Events: "connections" when another one opened or one
 * of several broke, "close" at the end
 * (then `error` says why). A closed client stays closed: make a new one to connect again.
 */
export class DirectClient extends EventTarget {
	state: 'new' | 'connecting' | 'connected' | 'closed' = 'new';
	/** Why it closed. */
	error?: DirectError;
	private links: Link[] = [];
	private gather = 2000;

	/** How many of the connections are open now. */
	get openConnections(): number { return this.links.filter((l) => l.open).length; }

	constructor(private o: Options) { super(); }

	/** Resolves when the first connection is there; others follow. Fails with a DirectError, and the client is closed. */
	async connect(): Promise<void> {
		if (this.state !== 'new') throw new Error('connect() works once');
		this.state = 'connecting';
		try {
			await this.dial();
			if (this.state !== 'connecting') throw this.error;
			this.state = 'connected';
		} catch (e) {
			this.shut(e instanceof DirectError ? e : new DirectError('signaling', e instanceof Error ? e.message : String(e)));
			throw this.error;
		}
	}

	/**
	 * Finds out whether a connection can be made, with a token as connect() needs, and closes it. It opens no stream, so the
	 * program on the device isn't asked anything. It never fails: the result says why. The client is closed then.
	 */
	async test(): Promise<TestResult> {
		const start = performance.now();
		this.o = { ...this.o, connections: 1 };
		this.gather = 5000; // a STUN server that doesn't answer in 2 seconds may still do
		try {
			await this.connect();
			const { way, rtt } = (await this.stats())[0] ?? {};
			return { ok: true, way, rtt, ms: Math.round(performance.now() - start) };
		} catch (e) {
			const { code, detail, message } = e instanceof DirectError ? e : new DirectError('signaling', String(e));
			return { ok: false, reason: code, detail, message, ms: Math.round(performance.now() - start) };
		} finally {
			this.close();
		}
	}

	/** Opens a stream to the program on the device. */
	open(o: OpenOptions = {}): DirectStream {
		return new DirectStream(channelWire(this.channel(o.connection)), o.window);
	}

	/** Opens a stream for a worker, which has the other end of the port's channel and calls portStream() with it. */
	openTo(port: MessagePort, o: Pick<OpenOptions, 'connection'> = {}) {
		join(channelWire(this.channel(o.connection)), port);
	}

	/** Each connection in numbers. */
	stats(): Promise<ConnectionStats[]> { return Promise.all(this.links.map((l) => l.stats())); }

	close() { this.shut(new DirectError('cancelled')); }

	private channel(n?: number): RTCDataChannel {
		if (this.state !== 'connected') throw this.error ?? new Error('not connected yet');
		const able = this.links.filter((l, i) => l.open && (n === undefined || n === i));
		const l = able.sort((a, b) => a.streams - b.streams)[0];
		if (!l) throw new DirectError('lost');
		return l.channel();
	}

	private shut(e: DirectError) {
		if (this.state === 'closed') return;
		this.state = 'closed';
		this.error = e;
		for (const l of this.links) l.close();
		this.dispatchEvent(new Event('close'));
	}

	private async dial() {
		if (typeof RTCPeerConnection === 'undefined') throw new DirectError('unsupported', 'this browser has no WebRTC');
		const cert = await RTCPeerConnection.generateCertificate({ name: 'ECDSA', namedCurve: 'P-256' } as EcKeyGenParams);
		const cfg: RTCConfiguration = { certificates: [cert], iceServers: this.o.stun?.length ? [{ urls: this.o.stun }] : [] };
		let why: Code | undefined;
		const n = Math.min(8, Math.max(1, this.o.connections ?? 4));
		const changed = () => { if (this.state === 'connected') this.dispatchEvent(new Event('connections')); };
		this.links = Array.from({ length: n }, () => new Link(cfg, changed, (code) => {
			why ??= code;
			if (this.state !== 'connected') return;
			if (this.openConnections) changed();
			else this.shut(new DirectError(why ?? 'lost'));
		}));
		const links = this.links;
		const offers = await Promise.all(links.map((l) => l.offer(this.gather)));
		const auth = await this.o.authorize({ fingerprint: fingerprint(offers[0]!) });
		const answers = await (this.o.signal ?? post)(auth, offers);
		if (answers?.length !== offers.length) throw new DirectError('signaling', 'not an answer for each offer');
		for (const a of answers) {
			if (fingerprint(a) !== normal(auth.device)) throw new DirectError('wrong_device', 'the answer is from another device');
		}
		await Promise.all(links.map((l, i) => l.answer(answers[i]!)));
		setTimeout(() => { for (const l of links) if (!l.open) l.close(); }, this.o.timeout ?? 10_000);
		const any = await Promise.any(links.map(async (l) => (await l.opened) || Promise.reject(new Error()))).catch(() => false);
		if (any) return;
		if (why) throw new DirectError(why);
		const detail = this.o.stun?.length ? blocked(links[0]!.outside, hasPublic(answers[0]!)) : 'no_path';
		throw new DirectError('no_direct_connection', `no direct connection (${detail})`, undefined, detail);
	}
}

/** One WebRTC connection. */
class Link {
	open = false;
	private channels = new Set<RTCDataChannel>();
	readonly opened: Promise<boolean>;
	private pc: RTCPeerConnection;
	private setOpened!: (ok: boolean) => void;
	private over = false;
	private timer?: ReturnType<typeof setTimeout>;
	private forwarded = new Set<string>();
	private last: Partial<ConnectionStats> = {};
	/** Whether the outside address is known: a STUN server answered, or none was needed. */
	outside = false;

	constructor(cfg: RTCConfiguration, opened: () => void, private closed: (code?: Code) => void) {
		this.pc = new RTCPeerConnection(cfg);
		this.opened = new Promise((r) => { this.setOpened = r; });
		const control = this.pc.createDataChannel('procy-control');
		control.onmessage = (e) => {
			const m = JSON.parse(e.data as string) as { hello?: number; error?: Code };
			if (m.hello === 1) { this.open = true; this.setOpened(true); opened(); }
			if (m.error || (m.hello && m.hello !== 1)) this.close(m.error ?? 'bad_request');
		};
		control.onclose = () => this.close();
		this.pc.onconnectionstatechange = () => {
			const s = this.pc.connectionState;
			clearTimeout(this.timer);
			if (s === 'failed' || s === 'closed') this.close();
			else if (s === 'disconnected') this.timer = setTimeout(() => this.close(), 5000); // it may come back
		};
	}

	get streams() { return this.channels.size; }

	/** The offer with every address in it. It waits for the STUN servers `wait` ms at most. */
	async offer(wait: number): Promise<string> {
		let failed = false;
		this.pc.onicecandidateerror = () => { failed = true; };
		this.pc.onicecandidate = (e) => { if (e.candidate?.type === 'srflx') this.outside = true; };
		const gathered = new Promise<void>((r) => {
			this.pc.onicegatheringstatechange = () => {
				if (this.pc.iceGatheringState !== 'complete') return;
				if (!failed) this.outside = true; // a computer whose own address is the outside one has no other
				r();
			};
			setTimeout(r, wait);
		});
		await this.pc.setLocalDescription();
		await gathered;
		return this.pc.localDescription!.sdp;
	}

	async answer(sdp: string) {
		for (const m of sdp.matchAll(/^a=candidate:forwarded \d+ \S+ \d+ (\S+) (\d+) /gm)) this.forwarded.add(`${m[1]} ${m[2]}`);
		if (!this.over) await this.pc.setRemoteDescription({ type: 'answer', sdp });
	}

	channel(): RTCDataChannel {
		const dc = this.pc.createDataChannel('procy-stream');
		dc.binaryType = 'arraybuffer';
		this.channels.add(dc);
		dc.addEventListener('close', () => this.channels.delete(dc));
		return dc;
	}

	close(code?: Code) {
		if (this.over) return;
		this.over = true;
		this.open = false;
		clearTimeout(this.timer);
		this.setOpened(false);
		this.pc.close();
		for (const dc of [...this.channels]) dc.dispatchEvent(new Event('close')); // browsers don't tell of what we close
		this.closed(code);
	}

	async stats(): Promise<ConnectionStats> {
		if (!this.over) {
			const s = await this.pc.getStats();
			for (const p of s.values()) {
				if (p.type === 'candidate-pair' && p.nominated && p.state === 'succeeded') {
					const from = s.get(p.localCandidateId), to = s.get(p.remoteCandidateId);
					this.last = {
						way: this.forwarded.has(`${to?.address} ${to?.port}`) ? 'forwarded' : to?.address?.includes(':') ? 'ipv6'
							: from?.candidateType === 'host' && to?.candidateType === 'host' ? 'local' : 'stun',
						rtt: p.currentRoundTripTime, received: p.bytesReceived, sent: p.bytesSent,
						path: `${from?.candidateType}/${to?.candidateType}`,
					};
				}
			}
		}
		return { ...this.last, open: this.open, streams: this.streams };
	}
}

function blocked(browser: boolean, device: boolean): Detail {
	return browser ? (device ? 'no_path' : 'device_udp') : device ? 'browser_udp' : 'both_udp';
}

/** Whether an SDP has an address that isn't one of a private network. */
function hasPublic(sdp: string): boolean {
	return Array.from(sdp.matchAll(/^a=candidate:\S+ \d+ \S+ \d+ (\S+) \d+ typ (\S+)/gm)).some(([, ip, typ]) => typ === 'srflx'
		|| !/^(10\.|127\.|169\.254\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.|f[cd]|fe[89ab]|::1$)/i.test(ip!));
}

function normal(fp: string) { return fp.trim().replace(/^sha-256\s+/i, '').toUpperCase(); }

/** The one key fingerprint in an SDP. */
function fingerprint(sdp: string): string {
	const all = new Set(Array.from(sdp.matchAll(/^a=fingerprint:(.+)$/gim), (m) => normal(m[1]!)));
	const [fp] = all;
	if (all.size !== 1 || !/^([0-9A-F]{2}:){31}[0-9A-F]{2}$/.test(fp ?? '')) throw new DirectError('bad_request', 'not one SHA-256 key in the description');
	return fp!;
}

async function post(a: Authorization, offers: string[]): Promise<string[]> {
	const r = await fetch(a.url, {
		method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token: a.token, offers }),
		credentials: 'omit', referrerPolicy: 'no-referrer', signal: AbortSignal.timeout(20_000),
	});
	const body = await r.json().catch(() => ({})) as { answers?: string[]; code?: Code; message?: string };
	if (r.status === 429) {
		throw new DirectError('rate_limited', 'too many attempts', Number(r.headers.get('Retry-After')) || 60);
	}
	if (!r.ok || !body.answers) throw new DirectError(body.code ?? 'signaling', body.message ?? `status ${r.status}`);
	return body.answers;
}
