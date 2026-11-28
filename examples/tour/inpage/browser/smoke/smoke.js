// Boots the in-page stack as a page would and asks the api for /health.
//   node smoke.js path/to/stack.wasm
"use strict";
const goroot = require("child_process").execSync("go env GOROOT").toString().trim();
const { PGlite } = require("@electric-sql/pglite");
const fs = require("fs");

globalThis.weftOpenDatabase = (id) => PGlite.create();
globalThis.require = require;
globalThis.fs = fs;
globalThis.path = require("path");
globalThis.TextEncoder = require("util").TextEncoder;
globalThis.TextDecoder = require("util").TextDecoder;
globalThis.performance ??= require("performance");
globalThis.crypto ??= require("crypto");
require(goroot + "/lib/wasm/wasm_exec");

const go = new Go();
go.env = { TMPDIR: require("os").tmpdir() };
go.exit = process.exit;
(async () => {
	const t0 = Date.now();
	const { instance } = await WebAssembly.instantiate(fs.readFileSync(process.argv[2]), go.importObject);
	go.run(instance);
	await weftStack.ready;
	console.log(`stack ready in ${Date.now() - t0} ms`);
	// Event-loop stalls, stamped with the wall clock to line up with Go's logs.
	let last = Date.now();
	setInterval(() => {
		const n = Date.now(), d = n - last - 50;
		if (d > 100) console.log(`${new Date(n).toISOString().slice(11, 19)} STALL ${d} ms`);
		last = n;
	}, 50);
	const res = await weftStack.fetch("/health");
	console.log("GET /health", res.status, await res.text());
	// A 204 has no body; a Response built with one throws, and a throw ends the stack.
	const noContent = await weftStack.fetch("/api/tour/dismiss", { method: "POST" });
	console.log("POST /api/tour/dismiss", noContent.status);
	const again = await weftStack.fetch("/health");
	console.log("GET /health after a 204", again.status, await again.text());
	await weftStack.seed();
	console.log(`${new Date().toISOString().slice(11, 19)} seeded`);
	await new Promise((r) => setTimeout(r, 4000));
	for (const p of (process.env.PROBE || "").split(";;").filter(Boolean)) {
		const r = await weftStack.fetch("/api/shell/exec", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ pipeline: p, range: "1h.." }) });
		console.log("PROBE", p, "=>", (await r.text()).replace(/\n+/g, " ").slice(0, 700));
	}
	await new Promise((r) => setTimeout(r, 100));
	process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });
