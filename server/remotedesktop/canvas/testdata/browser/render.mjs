// Draws Guacamole instructions with the real guacamole-common-js in headless Chromium, for the golden pictures of
// golden_test.go, which runs it:
//
//	node render.mjs job.json
//
// job.json: {"guacamole": "path/to/guacamole-common.js", "out": "dir", "scenarios": [{"name", "file", "checkpoints",
// "layers"}]}.
// file holds the instructions as guacd sends them; checkpoints are byte offsets in it, the last one its length. At
// each, the picture is written as <name>-<k>.png (the default layer), <name>-<k>-flat.png if layers is set (what the
// screen shows, Guacamole.Display.flatten), and <name>-<k>-pointer.png with <name>-<k>-pointer.json (the hotspot).
// NODE_PATH must lead to playwright.
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";

const { chromium } = createRequire(import.meta.url)("playwright"); // found through NODE_PATH

const job = JSON.parse(readFileSync(process.argv[2], "utf8"));
const library = readFileSync(job.guacamole, "utf8").replace(/module\.exports = Guacamole;\s*$/, "window.Guacamole = Guacamole;");

const browser = await chromium.launch();
const page = await browser.newPage();
// A secure origin, for ImageDecoder, which the client uses where there is one. Nothing is fetched.
await page.route("https://render.invalid/", (route) =>
	route.fulfill({ contentType: "text/html", body: "<!DOCTYPE html><html><body></body></html>" }));
await page.goto("https://render.invalid/");
await page.addScriptTag({ content: library });
const hasDecoder = await page.evaluate(() => !!(window.ImageDecoder && window.ReadableStream));
if (!hasDecoder) {
	throw new Error("this Chromium has no ImageDecoder: guacamole-common-js would draw images at their end");
}

for (const s of job.scenarios) {
	console.error(`drawing ${s.name}`);
	const text = readFileSync(s.file); // bytes: checkpoints count bytes
	await page.evaluate(() => {
		const tunnel = new Guacamole.Tunnel();
		tunnel.sendMessage = () => {};
		const client = new Guacamole.Client(tunnel);
		const parser = new Guacamole.Parser();
		parser.oninstruction = (opcode, args) => tunnel.oninstruction(opcode, args);
		const display = client.getDisplay();
		window.pointer = null;
		display.oncursor = (canvas, x, y) => {
			window.pointer = { png: canvas.width && canvas.height ? canvas.toDataURL("image/png") : "", x, y };
		};
		document.body.replaceChildren(display.getElement());
		window.guac = { parser, display };
	});
	let from = 0;
	for (const [k, to] of s.checkpoints.entries()) {
		const chunk = text.subarray(from, to).toString("utf8");
		from = to;
		const shot = await page.evaluate(async ([chunk, layers]) => {
			const { parser, display } = window.guac;
			parser.receive(chunk);
			await new Promise((done) => display.flush(done));
			const png = (canvas, w, h) => {
				if (!w || !h) return "";
				const c = document.createElement("canvas");
				c.width = w;
				c.height = h;
				const ctx = c.getContext("2d");
				ctx.globalCompositeOperation = "copy";
				ctx.drawImage(canvas, 0, 0, w, h, 0, 0, w, h);
				return c.toDataURL("image/png");
			};
			const layer = display.getDefaultLayer();
			return {
				layer: png(layer.getCanvas(), layer.width, layer.height),
				flat: layers && layer.width && layer.height ? display.flatten().toDataURL("image/png") : "",
				pointer: window.pointer,
			};
		}, [chunk, !!s.layers]);
		const write = (suffix, url) => {
			if (url) writeFileSync(`${job.out}/${s.name}-${k}${suffix}.png`, Buffer.from(url.split(",")[1], "base64"));
		};
		write("", shot.layer);
		write("-flat", shot.flat);
		if (shot.pointer) {
			write("-pointer", shot.pointer.png);
			writeFileSync(`${job.out}/${s.name}-${k}-pointer.json`, JSON.stringify({ x: shot.pointer.x, y: shot.pointer.y }));
		}
	}
}
await browser.close();
