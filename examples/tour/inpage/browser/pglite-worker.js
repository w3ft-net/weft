// One PGlite in a worker, so creating it, and every query and insert after, runs off
// the page's thread. The page talks to it through pglite-proxy.js.
import { PGlite } from "https://cdn.jsdelivr.net/npm/@electric-sql/pglite@0.6.1/dist/index.js";

// Types Go parses from their text: a JS Number cannot hold a bigint, and a Date has
// lost the microseconds and the zone. (The parsers live here because a function
// cannot cross to the page.)
const textual = [20, 1082, 1114, 1184, 1700, 114, 3802];
const identity = (v) => v;
const parsers = Object.fromEntries(textual.map((oid) => [oid, identity]));

let db;
const ready = PGlite.create();

onmessage = async ({ data: { id, op, sql, params } }) => {
	try {
		db ??= await ready;
		let result;
		if (op === "exec") result = await db.exec(sql);
		else if (op === "query") result = await db.query(sql, params, { rowMode: "array", parsers });
		else if (op === "close") result = await db.close();
		postMessage({ id, result });
	} catch (e) {
		postMessage({ id, error: String(e?.message ?? e) });
	}
};
