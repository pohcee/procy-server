import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const speed = (n, ms) => Math.round(n / 1e4 / (ms / 1000)) / 100; // MB/s
const small = (sums) => Object.keys(sums).filter((n) => !n.startsWith('big') && !n.startsWith('many'));

export const scenarios = {
	async connects({ page, sums }) {
		const out = await page.evaluate(async () => {
			const t = performance.now();
			let events = 0;
			const c = await client({}, (c) => c.addEventListener('connections', () => { events++; }));
			const ms = performance.now() - t, first = c.openConnections;
			const md5 = (await file(c, 'f1')).md5;
			await sleep(1500);
			return { ms, md5, first, events, open: c.openConnections, stats: await c.stats() };
		});
		assert.equal(out.md5, sums.f1);
		assert.ok(out.first >= 1 && out.first + out.events === out.open, JSON.stringify(out));
		return { ms: Math.round(out.ms), ...out.stats[0], connections: out.stats.filter((s) => s.open).length };
	},
	// Every byte arrives, in order: in a page, in a worker, several streams at once.
	async files({ page, sums }) {
		const all = small(sums);
		const out = await page.evaluate(async (all) => {
			const c = await client();
			const got = await Promise.all(all.map(async (id) => [id, (await file(c, id)).md5]));
			const ch = new MessageChannel(), w = new Worker('/worker.js', { type: 'module' });
			const worker = new Promise((r) => { w.onmessage = (e) => r(e.data); });
			c.openTo(ch.port1);
			w.postMessage({ port: ch.port2, ask: ask(c, 'file', { id: 'mid' }) }, [ch.port2]);
			const res = { got: Object.fromEntries(got), worker: await worker };
			const t = performance.now(), left = async () => (await c.stats()).reduce((n, s) => n + s.streams, 0);
			while ((res.left = await left()) && performance.now() - t < 20_000) await sleep(20);
			res.which = await (await fetch('/v1/connections')).text();
			res.ms = Math.round(performance.now() - t);
			return res;
		}, all);
		for (const id of all) assert.equal(out.got[id], sums[id], id);
		assert.equal(out.worker.md5, sums.mid);
		assert.equal(out.left, 0, 'streams that ended are gone: ' + out.which);
		return { goneAfter: out.ms };
	},
	// Both directions at once, and an answer after the browser's end.
	async both({ page }) {
		const out = await page.evaluate(async () => {
			const c = await client();
			const data = new Uint8Array(20 << 20);
			for (let i = 0; i < data.length; i += 65536) crypto.getRandomValues(data.subarray(i, i + 65536));
			const h = new MD5(); h.update(data); const want = h.hex();
			const send = async (w) => { for (let i = 0; i < data.length; i += 100_000) await w.write(data.subarray(i, i + 100_000)); await w.close(); };
			const e = await start(c, 'echo');
			const [echo] = await Promise.all([read(e.s.readable), send(e.w)]);
			await e.s.closed;
			const s = await start(c, 'sum');
			await send(s.w);
			const sum = await new Response(s.s.readable).text();
			return { want, echo: echo.md5, sum };
		});
		assert.equal(out.echo, out.want);
		assert.equal(out.sum, `${20 << 20} ${out.want}`);
	},
	async speed({ page, sums }) {
		const n = Number(process.env.LINKS ?? 4), each = Number(process.env.STREAMS ?? 1), window = Number(process.env.WINDOW ?? 1 << 20);
		const out = await page.evaluate(async ({ n, each, window }) => {
			const c = await client({ connections: n });
			while ((await c.stats()).some((s) => !s.open)) await sleep(20);
			let bytes = 0, before = 0;
			const each1s = [], clock = setInterval(() => { each1s.push(Math.round((bytes - before) / 1e5) / 10); before = bytes; }, 1000);
			const t = performance.now();
			const stop = t + 15000;
			await Promise.all(Array.from({ length: n * each }, async (_, i) => {
				const { s, w } = await start(c, 'file', { id: 'big' }, { connection: i % n, window });
				const r = s.readable.getReader();
				while (performance.now() < stop) { const { value, done } = await r.read(); if (done) break; bytes += value.length; }
				await r.cancel().catch(() => {}); w.abort().catch(() => {});
			}));
			clearInterval(clock);
			return { bytes, each1s, ms: performance.now() - t, stats: await c.stats() };
		}, { n, each, window });
		return { links: n, streams: n * each, window, MBps: speed(out.bytes, out.ms), each1s: out.each1s.join(' '), rtt: out.stats[0].rtt };
	},
	async many({ page, sums }) {
		const all = Object.keys(sums).filter((n) => n.startsWith('many'));
		const out = await page.evaluate(async (all) => {
			const c = await client();
			const t = performance.now();
			let bytes = 0;
			const got = await Promise.all(all.map(async (id) => { while (window.busy > 40) await sleep(5); window.busy = (window.busy ?? 0) + 1; const r = await file(c, id); window.busy--; bytes += r.n; return r.md5; }));
			return { got, bytes, ms: performance.now() - t };
		}, all);
		assert.deepEqual(out.got, all.map((id) => sums[id]));
		return { files: all.length, MBps: speed(out.bytes, out.ms), ms: Math.round(out.ms) };
	},
	async backpressure({ page }) {
		const out = await page.evaluate(async () => {
			const c = await client({ connections: 1 });
			const { s } = await start(c, 'endless');
			const r = s.readable.getReader();
			await r.read();
			await sleep(1500);
			const a = (await c.stats())[0].received;
			await sleep(1000);
			const b = (await c.stats())[0].received;
			const other = (await file(c, 'mid')).n; // a stream that nobody reads doesn't hold up others
			await r.cancel();
			await sleep(500);
			return { a, more: b - a, other, code: await code(s.closed) };
		});
		assert.ok(out.a < 1.3 * (1 << 20) && out.more < 5000, JSON.stringify(out));
		assert.equal(out.other, 5000000);
		assert.equal(out.code, 'cancelled');
		const log = readFileSync(`${process.env.T}/agent-dev.log`, 'utf8').match(/endless: (\d+) bytes, (.*)/);
		assert.match(log[2], /reset|broken pipe/);
		assert.ok(Number(log[1]) < 8 << 20, log[0]);
		return { programWrote: Number(log[1]) };
	},
	async breaks({ page, device }) {
		const out = await page.evaluate(async () => {
			const o = {};
			const c = await client();
			c.fp2 = c.fp;
			const r = await start(c, 'reset');
			o.reset = await code(read(r.s.readable));
			const wrong = await start({ ...c, open: (x) => c.open(x), fp: '00' }, 'file', { id: 'f1' });
			o.program = await new Response(wrong.s.readable).text();
			const many = [];
			for (let i = 0; i < 70; i++) { const s = c.open(); many.push(s); s.writable.getWriter().write(enc(ask(c, 'echo') + '\n')).catch(() => {}); if (i % 10 === 9) await sleep(50); }
			for (let i = 0; i < 20 && !(o.busy >= 6); i++) {
				await sleep(200);
				o.all = (await Promise.all(many.map((s) => Promise.race([code(s.closed), sleep(50)])))).map(String);
				o.busy = o.all.filter((x) => x === 'busy').length;
			}
			window.c = c;
			window.hung = code(many[1].closed);
			return o;
		}).catch((e) => ({ e: e.message }));
		assert.equal(out.reset, 'unavailable', JSON.stringify(out));
		assert.equal(out.program, 'no');
		assert.ok(out.busy >= 6 && out.busy <= 8, `busy: ${out.all}`);
		await device('DELETE', '/v1/connections?all=true');
		assert.equal(await page.evaluate(() => window.hung), 'lost');
		assert.equal(await page.evaluate(() => `${c.state} ${c.error.code}`), 'closed closed');
	},
	async refuses({ page }) {
		const out = await page.evaluate(async () => ({
			device: await code(client({ authorize: async ({ fingerprint }) => ({ ...await window.auth('dev', fingerprint), device: 'sha-256 AA:BB' }) })),
			gone: await code(client({ authorize: async () => ({ url: '/v1/nothing', token: 'x', device: window.fp }) })),
			api: await code(client({ authorize: async () => { throw new Error('no'); } })),
		}));
		assert.deepEqual(out, { device: 'wrong_device', gone: 'signaling', api: 'signaling' });
	},
	// The offers' key is swapped on the way for another one: the handshake must fail.
	async swapped({ page, device }) {
		const out = await page.evaluate(async () => code(client({ timeout: 6000, signal: async (a, offers) => {
			offers = offers.map((s) => s.replace(/(a=fingerprint:sha-256 )(..)/g, (_, p, x) => p + (x === '00' ? '01' : '00')));
			const { token } = await window.auth('dev', offers[0].match(/a=fingerprint:sha-256 (\S+)/)[1]); // so that the device answers
			const r = await fetch('/v1/offer', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token, offers }) });
			window.answered = r.status;
			return (await r.json()).answers;
		} })));
		assert.equal(await page.evaluate(() => window.answered), 200);
		assert.equal(out, 'no_direct_connection');
	},
	async busy({ page }) {
		const out = await page.evaluate(async () => {
			const all = [];
			for (let i = 0; i < 4; i++) all.push(await code(client({ connections: 1 }).then(() => 1)));
			return all;
		});
		assert.deepEqual(out, ['ok 1', 'ok 1', 'ok 1', 'busy']);
	},
	// One page, two devices behind one router. WAY: how it must have got there.
	async devices({ page, sums }) {
		const out = await page.evaluate(async () => {
			const second = async ({ fingerprint }) => { window.fpOf2 = fingerprint; return { ...await window.auth('dev2', fingerprint), device: window.fp2 }; };
			const t = performance.now();
			const [a, b] = await Promise.all([client(), client({ authorize: second })]);
			const ms = Math.round(performance.now() - t);
			b.fp = window.fpOf2;
			const got = await Promise.all([file(a, 'mid'), file(b, 'mid'), file(a, 'f2'), file(b, 'f2')]);
			const stats = [...await a.stats(), ...await b.stats()];
			// the second device's address with the first one's key
			const mixed = await code(client({ authorize: async ({ fingerprint }) => ({ ...await window.auth('dev2', fingerprint), device: window.fp }) }));
			return { ms, differ: fp !== fp2, md5: got.map((g) => g.md5), ways: stats.map((s) => s.way), mixed };
		});
		assert.ok(out.differ);
		assert.deepEqual(out.md5, [sums.mid, sums.mid, sums.f2, sums.f2]);
		assert.equal(out.mixed, 'wrong_device');
		if (process.env.WAY) assert.deepEqual([...new Set(out.ways)], [process.env.WAY]);
		return { ms: out.ms, ways: out.ways.join(' ') };
	},
	// What test() says. WANT: the detail when there is no connection.
	async test({ page }) {
		const out = await page.evaluate(async () => {
			const one = (o = {}) => new DirectClient({ stun: window.stun, authorize: async ({ fingerprint }) => ({ ...await auth('dev', fingerprint), device: window.fp }), ...o });
			const c = one(), r = await c.test();
			return { r, state: c.state, wrong: await one({ authorize: async ({ fingerprint }) => ({ ...await auth('dev', fingerprint), device: 'AA' }) }).test(),
				gone: await one({ authorize: async () => { throw new Error('no'); } }).test() };
		});
		assert.equal(out.state, 'closed');
		assert.equal(out.wrong.reason, 'wrong_device');
		assert.equal(out.gone.reason, 'signaling');
		if (process.env.WANT) assert.deepEqual([out.r.ok, out.r.reason, out.r.detail], [false, 'no_direct_connection', process.env.WANT], JSON.stringify(out.r));
		else assert.ok(out.r.ok && out.r.way, JSON.stringify(out.r));
		return out.r;
	},
	// Through the server, and what refuses it. TOKEN_PATH and TUNNEL_PATH have to allow it.
	async relay({ page, sums }) {
		const out = await page.evaluate(async () => {
			const t = performance.now(), c = await client(), ms = Math.round(performance.now() - t);
			const o = { ms, way: c.way, why: c.directError?.code, stats: await c.stats(), md5: (await file(c, 'mid')).md5 };
			o.never = await code(client({ path: 'direct' }));
			o.wrong = await code(client({ authorize: async ({ fingerprint }) => ({ ...await window.auth('dev', fingerprint), device: window.fp2 }) }));
			// a token of somebody else's key
			const other = await window.auth('dev', window.fp);
			o.stolen = await code(client({ path: 'relay', authorize: async () => ({ ...other, device: window.fp }) }));
			return o;
		});
		assert.equal(out.way, 'relay');
		assert.equal(out.stats[0].way, 'relay');
		assert.equal(out.md5, sums.mid);
		assert.equal(out.wrong, 'wrong_device');
		assert.equal(out.stolen, 'refused');
		assert.match(out.never, /no_direct_connection|relay_only/);
		return out;
	},
	// The speed test that Procy's website has, over either way.
	async measure({ page }) {
		const out = await page.evaluate(async () => {
			const o = {}, { token } = (await (await fetch('/procy/login')).json()).data;
			for (const path of ['direct', 'relay']) {
				const c = new DirectClient({ path, stun: window.stun, authorize: async () => ({ url: '', token: '', device: '' }),
					signal: async (a, offers) => (await (await fetch('/procy/clients/dev/direct/test', { method: 'POST', body: JSON.stringify({ offers }) })).json()).data.answers,
					socket: () => new WebSocket('ws://203.0.113.1:3000/api/v1/ws/clients/dev/direct/test?access_token=' + token) });
				o[path] = await c.measure({ seconds: 2 });
			}
			return o;
		});
		for (const r of Object.values(out)) assert.ok(r.ok && r.down > 1e6 && r.up > 1e6, JSON.stringify(out));
		return out;
	},
	async nodirect({ page }) {
		const out = await page.evaluate(async () => { const t = performance.now(); return { code: await code(client()), ms: Math.round(performance.now() - t) }; });
		assert.equal(out.code, 'no_direct_connection');
		assert.ok(out.ms < 14000);
		return out;
	},
};
