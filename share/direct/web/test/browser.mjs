// Runs in the browser's network: serves the page on localhost, starts Chrome and runs the scenarios.
// With PROCY (a folder) the offers go to a Procy server with tokens, as in an application; else straight to the device.
// node test/browser.mjs FOLDER-OF-SOCKETS SUMS.json SCENARIO...   STUN: servers, unless they are those of net.sh
import http from 'node:http';
import { createPrivateKey, sign } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { chromium } from 'playwright-core';

const [sockets, sumsFile, ...names] = process.argv.slice(2);
const sums = JSON.parse(readFileSync(sumsFile, 'utf8'));
const dist = new URL('../dist/index.js', import.meta.url);

export function device(method, path, body, name = 'dev') {
	return new Promise((resolve, reject) => {
		const req = http.request({ socketPath: `${sockets}/${name}.sock`, method, path, headers: { 'Content-Type': 'application/json' } }, (res) => {
			let s = '';
			res.on('data', (d) => { s += d; });
			res.on('end', () => resolve({ status: res.statusCode, body: s }));
		});
		req.on('error', reject);
		req.end(body && JSON.stringify(body));
	});
}

const procy = process.env.PROCY && createPrivateKey(readFileSync(`${process.env.PROCY}/token.pem`));
// what the page's application answers
function authorize(name, fp) {
	if (!procy) return { url: name === 'dev' ? '/v1/offer' : `/${name}/v1/offer`, token: 'x' };
	const part = (o) => Buffer.from(JSON.stringify(o)).toString('base64url');
	const s = `${part({ alg: 'EdDSA', kid: 'k1' })}.${part({ aud: 'procy-direct', device: name, fp, path: process.env.TOKEN_PATH, exp: Math.floor(Date.now() / 1000) + 60 })}`;
	return { url: 'http://203.0.113.1:3000/api/v1/direct/default/connect', token: `${s}.${sign(null, Buffer.from(s), procy).toString('base64url')}` };
}

const server = http.createServer(async (req, res) => {
	const file = { '/': ['text/html', '<!doctype html><title>test</title>'], '/index.js': ['text/javascript', readFileSync(dist)],
		'/md5.js': ['text/javascript', readFileSync(new URL('./md5.js', import.meta.url))],
		'/worker.js': ['text/javascript', readFileSync(new URL('./worker.js', import.meta.url))] }[req.url];
	if (file) return res.writeHead(200, { 'Content-Type': file[0] }).end(file[1]);
	let s = '';
	for await (const d of req) s += d;
	if (req.url === '/authorize') {
		const { name, fp } = JSON.parse(s);
		return res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify(authorize(name, fp)));
	}
	if (req.url.startsWith('/procy/')) { // what an administrator's browser may ask Procy
		const r = await fetch(`http://203.0.113.1:3000/api/v1/${req.url.slice(7)}`, { method: req.method, body: s || undefined, headers: {
			Authorization: `Basic ${btoa('admin:test-password')}`, 'Content-Type': 'application/json' } });
		return res.writeHead(r.status, { 'Content-Type': 'application/json' }).end(await r.text());
	}
	const [, name, path] = req.url.match(/^\/(dev2)(\/.*)$/) ?? [, 'dev', req.url];
	const r = await device(req.method, path, s && JSON.parse(s), name);
	res.writeHead(r.status, { 'Content-Type': 'application/json' }).end(r.body);
}).listen(procy ? 8000 : 0, '127.0.0.1');
await new Promise((r) => server.on('listening', r));

const browser = await chromium.launch({ executablePath: process.env.CHROME ?? '/usr/bin/google-chrome', args: ['--no-sandbox'] });
const { scenarios } = await import('./scenarios.mjs');
let bad = 0;
for (const name of names) {
	const page = await (await browser.newContext()).newPage();
	page.on('pageerror', (e) => console.log('  page error:', e.message));
	page.on('console', (m) => console.log('  page:', m.text()));
	await page.goto(`http://127.0.0.1:${server.address().port}/`);
	await page.addScriptTag({ type: 'module', content: `
		import * as d from '/index.js'; import { MD5 } from '/md5.js';
		Object.assign(window, d, { MD5 });
		const key = async (at) => (await (await fetch(at + '/v1/identity')).json()).fingerprint;
		window.fp = await key(''); window.fp2 = await key('/dev2');
		window.auth = async (name, fp) => (await fetch('/authorize', { method: 'POST', body: JSON.stringify({ name, fp }) })).json();
		window.stun = ${JSON.stringify(process.env.STUN?.split(' ') ?? ['stun:203.0.113.1:3478', ...(process.env.IPV6 ? ['stun:[2600:c::1]:3478'] : [])])};
		window.client = async (o = {}, before = () => {}) => {
			const c = new d.DirectClient({
				stun: window.stun, connections: 4,
				authorize: async ({ fingerprint }) => { c.fp = fingerprint; return { ...await auth('dev', fingerprint), device: window.fp }; },
				...o,
			});
			before(c);
			await c.connect();
			return c;
		};
		window.ask = (c, op, o = {}) => JSON.stringify({ op, fp: c.fp, ...o });
		window.enc = (s) => new TextEncoder().encode(s);
		window.start = async (c, op, o = {}, open = {}) => {
			const s = c.open(open), w = s.writable.getWriter();
			await w.write(enc(ask(c, op, o) + '\\n'));
			return { s, w };
		};
		window.read = async (r, onData) => {
			const h = new MD5(); let n = 0;
			for await (const b of r) { h.update(b); n += b.length; await onData?.(n, b); }
			return { md5: h.hex(), n };
		};
		window.file = async (c, id, onData, open) => { const { s, w } = await start(c, 'file', { id }, open); void w.close(); return read(s.readable, onData); };
		window.code = (p) => p.then((x) => 'ok ' + JSON.stringify(x), (e) => e.code ?? String(e));
		window.sleep = (ms) => new Promise((r) => setTimeout(r, ms));
		window.up = true;` });
	await page.waitForFunction(() => window.up);
	const started = Date.now();
	try {
		const out = await Promise.race([scenarios[name]({ page, sums, device }), new Promise((_, r) => setTimeout(() => r(new Error('took too long')), 280_000))]);
		console.log(`ok    ${name} (${Date.now() - started} ms) ${out ? JSON.stringify(out) : ''}`);
	} catch (e) {
		bad++;
		console.log(`FAIL  ${name}: ${e.stack}`);
	}
	await page.context().close();
}
await browser.close();
server.close();
process.exit(bad ? 1 : 0);
