// The tour's stack in a worker: the Go program, and the PGlites it opens in workers of
// their own. The page (boot.js) starts it and sends it the app's /api/ requests.
importScripts("/wasm_exec.js");

const say = (t, extra) => postMessage({ t, ...extra });

// Go writes its log and its last words with console.log/error; the page's console is
// where they can be read, so send them there.
for (const level of ["log", "error"]) {
	console[level] = (...args) => say("log", { level, text: args.join(" ") });
}
let sync; // the page's shared buffer, for the blocking requests the shell makes

onmessage = async ({ data: m }) => {
	if (m.t === "start") return start(m);
	if (m.t === "abort") return aborts.get(m.id)?.abort();
	if (m.t === "req") return request(m);
	if (m.t === "sync") return syncRequest(m);
};

async function start(m) {
	try {
		sync = m.sync;
		const { openDatabase } = await import("/pglite-proxy.js");
		globalThis.weftOpenDatabase = openDatabase;
		const go = new Go();
		// The Go program is the stack: when it exits there is nothing left to answer.
		go.exit = (code) => say("exit", { code });
		say("status", { text: "loading the stack…" });
		const { instance } = await WebAssembly.instantiate(await (await fetch("/stack.wasm")).arrayBuffer(), go.importObject);
		go.run(instance);
		await weftStack.ready;
		say("status", { text: "setting up the demo…" });
		await weftStack.seed();
		say("ready");
	} catch (e) {
		say("error", { message: String(e?.message ?? e) });
	}
}

const aborts = new Map();

const call = (m, signal) =>
	weftStack.fetch(m.url, { method: m.method, headers: new Headers(m.headers), body: m.body ?? undefined, signal });

// request answers one fetch, streaming the body back as the api writes it.
async function request(m) {
	const ac = new AbortController();
	aborts.set(m.id, ac);
	try {
		const res = await call(m, ac.signal);
		say("head", { id: m.id, status: res.status, headers: [...res.headers] });
		const reader = res.body.getReader();
		for (;;) {
			const { done, value } = await reader.read();
			if (done) break;
			postMessage({ t: "chunk", id: m.id, data: value }, [value.buffer]);
		}
		say("end", { id: m.id });
	} catch (e) {
		say("err", { id: m.id, message: String(e?.message ?? e) });
	} finally {
		aborts.delete(m.id);
	}
}

// syncRequest answers a blocking one: the page is spinning on the shared buffer's
// flag. Layout: Int32 [flag, status, length], then the body from byte 16.
async function syncRequest(m) {
	const ctl = new Int32Array(sync);
	const data = new Uint8Array(sync, 16);
	let status = 502, body = new Uint8Array(0);
	try {
		const res = await call(m);
		body = new Uint8Array(await res.arrayBuffer());
		status = res.status;
		if (body.length > data.length) {
			body = new TextEncoder().encode(`response of ${body.length} bytes does not fit the ${data.length}-byte sync buffer`);
			status = 413;
		}
	} catch (e) {
		body = new TextEncoder().encode(String(e?.message ?? e));
	}
	data.set(body);
	ctl[1] = status;
	ctl[2] = body.length;
	Atomics.store(ctl, 0, 1);
}
