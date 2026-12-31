import { portStream } from './index.js';
import { MD5 } from './md5.js';
onmessage = async (e) => {
	const { port, ask } = e.data;
	const s = portStream(port), h = new MD5(); let n = 0;
	try {
		const w = s.writable.getWriter();
		await w.write(new TextEncoder().encode(ask + '\n'));
		void w.close();
		for await (const b of s.readable) { h.update(b); n += b.length; }
		await s.closed;
		postMessage({ md5: h.hex(), n });
	} catch (err) { postMessage({ code: err.code ?? String(err) }); }
};
