// Puts the tour's whole stack behind the page, then lets the web app start. A
// classic script first in <head>.
//
// The stack runs in a worker (stack-worker.js). This script answers the app's /api/
// requests from it, so the app and the shell wasm run unchanged and cannot tell it
// from a server:
//  - fetch and async XHR are relayed by message, the response streaming back;
//  - the shell's file-system calls are blocking XHR, which the page cannot wait for
//    with Atomics.wait (not allowed on its thread), so it spins on a
//    SharedArrayBuffer the worker fills in. That needs the page cross-origin
//    isolated: COOP same-origin and COEP credentialless (see serve.py).
//
// The app's own script is held back (the build rewrites its type to text/weft-app)
// until the stack is seeded: its first requests would otherwise find nothing.
(() => {
	const SYNC_BYTES = 8 << 20;
	const SYNC_TIMEOUT_MS = 30000;
	const splash = document.createElement("div");
	splash.style.cssText = "position:fixed;inset:0;display:grid;place-items:center;background:#0b0d10;color:#c9d1d9;font:14px monospace;z-index:99999";
	splash.textContent = "starting weft…";
	document.addEventListener("DOMContentLoaded", () => document.body.append(splash));
	const status = (m) => { splash.textContent = m; };

	const isAPI = (u) => u.origin === location.origin && u.pathname.startsWith("/api/");
	const realFetch = window.fetch.bind(window);
	const NativeXHR = window.XMLHttpRequest;

	let worker;
	const sync = typeof SharedArrayBuffer === "function" ? new SharedArrayBuffer(16 + SYNC_BYTES) : null;
	const calls = new Map();
	let next = 0;

	// fetch: send the request to the worker, and answer with a Response whose body
	// is fed by the worker's chunks.
	const relay = (url, init) => new Promise((resolve, reject) => {
		const id = next++;
		let ctrl;
		const stream = new ReadableStream({ start: (c) => { ctrl = c; }, cancel: () => worker.postMessage({ t: "abort", id }) });
		calls.set(id, {
			head: (m) => resolve(new Response([204, 205, 304].includes(m.status) ? null : stream, { status: m.status, headers: m.headers })),
			chunk: (data) => ctrl.enqueue(data),
			end: () => { ctrl.close(); calls.delete(id); },
			err: (message) => { calls.delete(id); reject(new TypeError(message)); try { ctrl.error(new Error(message)); } catch {} },
		});
		init.signal?.addEventListener("abort", () => { worker.postMessage({ t: "abort", id }); calls.get(id)?.err("aborted"); });
		worker.postMessage({ t: "req", id, url, method: init.method, headers: init.headers, body: init.body });
	});

	window.fetch = async (input, init = {}) => {
		const req = typeof Request !== "undefined" && input instanceof Request ? input : null;
		const url = new URL(req ? req.url : String(input), location.href);
		if (!isAPI(url)) return realFetch(input, init);
		await window.weftBooted;
		const method = init.method ?? req?.method ?? "GET";
		return relay(url.pathname + url.search, {
			method,
			headers: [...new Headers(init.headers ?? req?.headers ?? {})],
			body: method === "GET" || method === "HEAD" ? undefined : (init.body ?? (req ? await req.text() : undefined)),
			signal: init.signal ?? req?.signal,
		});
	};

	// syncCall is one blocking request: post it, then spin until the worker sets the
	// flag. The page is already blocked by the XHR it stands in for.
	function syncCall(req) {
		const ctl = new Int32Array(sync);
		Atomics.store(ctl, 0, 0);
		worker.postMessage({ t: "sync", ...req });
		const t0 = performance.now();
		while (Atomics.load(ctl, 0) === 0) {
			if (performance.now() - t0 > SYNC_TIMEOUT_MS) return { status: 504, text: "the stack did not answer" };
		}
		const body = new Uint8Array(ctl[2]);
		body.set(new Uint8Array(sync, 16, ctl[2]));
		return { status: ctl[1], text: new TextDecoder().decode(body) };
	}

	// A blocking XHR for the api is answered by syncCall; anything else is a real XHR.
	window.XMLHttpRequest = class extends NativeXHR {
		#sync = false;
		#req = null;
		#res = null;
		open(method, url, async = true, ...rest) {
			const u = new URL(url, location.href);
			this.#sync = async === false && isAPI(u);
			if (!this.#sync) return super.open(method, url, async, ...rest);
			this.#req = { method, url: u.pathname + u.search, headers: [] };
		}
		setRequestHeader(k, v) {
			if (this.#sync) this.#req.headers.push([k, v]);
			else super.setRequestHeader(k, v);
		}
		send(body) {
			if (!this.#sync) return super.send(body);
			this.#res = syncCall({ ...this.#req, body: typeof body === "string" ? body : null });
		}
		get status() { return this.#sync ? (this.#res?.status ?? 0) : super.status; }
		get responseText() { return this.#sync ? (this.#res?.text ?? "") : super.responseText; }
	};

	async function boot() {
		if (!sync || !crossOriginIsolated) throw new Error("the page is not cross-origin isolated (serve it with COOP same-origin and COEP credentialless)");
		worker = new Worker("/stack-worker.js");
		await new Promise((resolve, reject) => {
			worker.onmessage = ({ data: m }) => {
				if (m.t === "status") status(m.text);
				else if (m.t === "ready") resolve();
				else if (m.t === "error") reject(new Error(m.message));
				else if (m.t === "log") console[m.level](m.text);
				else if (m.t === "exit") console.error(`the stack exited with code ${m.code}`);
				else calls.get(m.id)?.[m.t](m.t === "head" ? m : m.t === "chunk" ? m.data : m.message);
			};
			worker.onerror = (e) => reject(new Error(e.message));
			worker.postMessage({ t: "start", sync });
		});
	}

	window.weftBooted = boot().then(() => {
		splash.remove();
		const app = document.querySelector('script[type="text/weft-app"]');
		const s = document.createElement("script");
		s.type = "module";
		s.src = app.getAttribute("src");
		document.head.append(s);
	});
	window.weftBooted.catch((e) => { status("could not start weft: " + e.message); console.error(e); });
})();
