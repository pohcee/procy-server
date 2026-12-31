import { DirectError, type Code } from './errors';

/** How much of a stream may be on its way or waiting to be read. */
export const WINDOW = 1 << 20;
const CHUNK = 32 << 10;

/** What a stream runs over: a data channel in the page, a MessagePort in a worker. */
export interface Wire {
	send(m: string | ArrayBuffer): void;
	close(): void;
	onmessage: (m: string | ArrayBuffer) => void;
	onclose: () => void;
}

interface Message { more?: number; end?: boolean; error?: Code }

/**
 * A two-way byte stream to the program on the device. Each direction ends by itself. Cancelling the readable or
 * aborting the writable breaks the whole stream off: the program sees its connection reset.
 */
export class DirectStream {
	/** Not reading it stops the program from sending more. */
	readonly readable: ReadableStream<Uint8Array<ArrayBuffer>>;
	/** A write is done when the device had room for it. */
	readonly writable: WritableStream<BufferSource>;
	/** Resolves when both directions ended, and rejects with a DirectError when the stream broke. */
	readonly closed: Promise<void>;

	private credit = 0;
	private taken = 0;
	private chunks: ArrayBuffer[] = [];
	private inEnd = false;
	private outEnd = false;
	private error?: DirectError;
	private wakeRead?: () => void;
	private wakeWrite?: () => void;
	private failWrite!: (e: DirectError) => void;
	private resolve!: () => void;
	private reject!: (e: DirectError) => void;
	private over = false;

	/** @internal */
	constructor(private wire: Wire, private window = WINDOW) {
		this.closed = new Promise((res, rej) => { this.resolve = res; this.reject = rej; });
		this.closed.catch(() => {}); // the streams tell it too
		wire.onmessage = (m) => this.got(m);
		wire.onclose = () => this.fail(new DirectError('lost'));
		this.readable = new ReadableStream({
			pull: async (c) => {
				while (!this.chunks.length && !this.inEnd && !this.error) await new Promise<void>((r) => { this.wakeRead = r; });
				const buf = this.chunks.shift();
				if (buf) {
					this.taken += buf.byteLength;
					if (this.taken >= this.window / 4 && !this.inEnd) { this.say({ more: this.taken }); this.taken = 0; }
					c.enqueue(new Uint8Array(buf));
				} else if (this.error) c.error(this.error);
				else c.close();
			},
			cancel: () => this.abort(),
		}, { highWaterMark: 0 });
		this.writable = new WritableStream({
			start: (c) => { this.failWrite = (e) => c.error(e); },
			write: async (b) => {
				const all = ArrayBuffer.isView(b) ? new Uint8Array(b.buffer, b.byteOffset, b.byteLength) : new Uint8Array(b);
				for (let off = 0; off < all.length;) {
					while (this.credit <= 0 && !this.error) await new Promise<void>((r) => { this.wakeWrite = r; });
					if (this.error) throw this.error;
					const n = Math.min(CHUNK, all.length - off, this.credit);
					this.credit -= n;
					this.wire.send(all.slice(off, off + n).buffer as ArrayBuffer);
					off += n;
				}
			},
			close: () => { this.outEnd = true; this.say({ end: true }); this.finish(); },
			abort: () => this.abort(),
		});
		this.say({ more: window });
	}

	/** Breaks the stream off. */
	abort() {
		if (this.over) return;
		this.say({ error: 'cancelled' });
		this.fail(new DirectError('cancelled'));
	}

	private say(m: Message) { if (!this.over) this.wire.send(JSON.stringify(m)); }

	private got(m: string | ArrayBuffer) {
		if (typeof m !== 'string') {
			this.chunks.push(m);
			return this.wakeRead?.();
		}
		const msg = JSON.parse(m) as Message;
		if (msg.more) { this.credit += msg.more; this.wakeWrite?.(); }
		if (msg.end) { this.inEnd = true; this.wakeRead?.(); this.finish(); }
		if (msg.error) this.fail(new DirectError(msg.error));
	}

	private finish() {
		if (this.over || !this.inEnd || !this.outEnd) return;
		this.over = true;
		this.wire.close();
		this.resolve();
	}

	private fail(e: DirectError) {
		if (this.over) return;
		this.over = true;
		this.error = e;
		// After its end, what the device sent is whole, and can still be read.
		if (!this.inEnd) this.chunks = [];
		this.failWrite(e);
		this.wakeRead?.();
		this.wakeWrite?.();
		this.wire.close();
		this.reject(e);
	}
}

/** The page's end of a data channel. */
export function channelWire(dc: RTCDataChannel): Wire {
	let early: (string | ArrayBuffer)[] | undefined = dc.readyState === 'connecting' ? [] : undefined;
	const w: Wire = {
		send: (m) => {
			if (early) early.push(m);
			else if (dc.readyState === 'open') dc.send(m as ArrayBuffer);
		},
		close: () => dc.close(), // what was sent before still goes
		onmessage: () => {}, onclose: () => {},
	};
	dc.onopen = () => { const all = early ?? []; early = undefined; for (const m of all) dc.send(m as ArrayBuffer); };
	dc.onmessage = (e) => w.onmessage(e.data as string | ArrayBuffer);
	dc.onclose = () => w.onclose();
	return w;
}

/** Joins a data channel and a port, whose other end is with a worker's portStream(). Buffers move, and aren't copied. */
export function join(wire: Wire, port: MessagePort) {
	let over = false;
	const close = () => { if (!over) { over = true; wire.close(); } };
	wire.onmessage = (m) => port.postMessage(m, typeof m === 'string' ? [] : [m]);
	wire.onclose = () => { if (!over) { over = true; port.postMessage(null); port.close(); } };
	port.onmessage = (e: MessageEvent<string | ArrayBuffer | null>) => {
		if (e.data === null) { close(); port.close(); } else wire.send(e.data);
	};
	port.addEventListener('close', close); // the worker is gone
}

/** For a worker: the stream that the page opened with DirectClient.openTo(port), from the port at the other end. */
export function portStream(port: MessagePort, o: { window?: number } = {}): DirectStream {
	const w: Wire = {
		send: (m) => port.postMessage(m, typeof m === 'string' ? [] : [m]),
		close: () => { port.postMessage(null); port.close(); },
		onmessage: () => {}, onclose: () => {},
	};
	port.onmessage = (e: MessageEvent<string | ArrayBuffer | null>) => {
		if (e.data === null) w.onclose();
		else w.onmessage(e.data);
	};
	return new DirectStream(w, o.window);
}
