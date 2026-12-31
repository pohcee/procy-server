// MD5 as data arrives, for the tests only.
const K = Uint32Array.from({ length: 64 }, (_, i) => Math.floor(Math.abs(Math.sin(i + 1)) * 2 ** 32));
const S = [7, 12, 17, 22, 5, 9, 14, 20, 4, 11, 16, 23, 6, 10, 15, 21];
export class MD5 {
	s = new Int32Array([0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476]); buf = new Uint8Array(64); n = 0; total = 0;
	update(b) {
		this.total += b.length;
		let i = 0;
		if (this.n) { while (i < b.length && this.n < 64) this.buf[this.n++] = b[i++]; if (this.n < 64) return; this.block(this.buf, 0); this.n = 0; }
		for (; i + 64 <= b.length; i += 64) this.block(b, i);
		while (i < b.length) this.buf[this.n++] = b[i++];
	}
	block(b, o) {
		const M = new Int32Array(16);
		for (let i = 0; i < 16; i++, o += 4) M[i] = b[o] | b[o + 1] << 8 | b[o + 2] << 16 | b[o + 3] << 24;
		let [A, B, C, D] = this.s;
		for (let i = 0; i < 64; i++) {
			let F, g;
			if (i < 16) { F = (B & C) | (~B & D); g = i; } else if (i < 32) { F = (D & B) | (~D & C); g = (5 * i + 1) & 15; }
			else if (i < 48) { F = B ^ C ^ D; g = (3 * i + 5) & 15; } else { F = C ^ (B | ~D); g = (7 * i) & 15; }
			F = (F + A + K[i] + M[g]) | 0; A = D; D = C; C = B;
			const r = S[(i >> 4) * 4 + (i & 3)]; B = (B + (F << r | F >>> 32 - r)) | 0;
		}
		this.s[0] += A; this.s[1] += B; this.s[2] += C; this.s[3] += D;
	}
	hex() {
		const total = this.total, pad = new Uint8Array((this.n < 56 ? 64 : 128) - this.n);
		pad[0] = 0x80;
		new DataView(pad.buffer).setBigUint64(pad.length - 8, BigInt(total) * 8n, true);
		this.update(pad);
		return Array.from(new Uint8Array(this.s.buffer), (x) => x.toString(16).padStart(2, '0')).join('');
	}
}
