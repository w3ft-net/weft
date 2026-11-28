// openDatabase(id) is weftOpenDatabase for a page: a PGlite in its own worker, as the
// {exec, query, close} the driver calls. The driver's query options are dropped: the
// worker asks for array rows and parses the textual types itself.
export function openDatabase() {
	const worker = new Worker(new URL("./pglite-worker.js", import.meta.url), { type: "module" });
	const pending = new Map();
	let next = 0;
	worker.onmessage = ({ data: { id, result, error } }) => {
		const p = pending.get(id);
		pending.delete(id);
		if (error !== undefined) p.reject(new Error(error));
		else p.resolve(result);
	};
	worker.onerror = (e) => {
		for (const p of pending.values()) p.reject(new Error(e.message));
		pending.clear();
	};
	const call = (msg) => new Promise((resolve, reject) => {
		const id = next++;
		pending.set(id, { resolve, reject });
		worker.postMessage({ id, ...msg });
	});
	return {
		exec: (sql) => call({ op: "exec", sql }),
		query: (sql, params) => call({ op: "query", sql, params: Array.from(params ?? []) }),
		close: () => call({ op: "close" }).finally(() => worker.terminate()),
	};
}
