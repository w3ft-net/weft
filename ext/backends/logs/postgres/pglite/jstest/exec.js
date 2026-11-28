#!/usr/bin/env node
// A go_js_wasm_exec that first puts PGlite where the driver looks for it:
// globalThis.weftOpenDatabase(id) resolves to a fresh in-memory database.
//
//	go test -exec "$PWD/jstest/exec.js" ./...   (GOOS=js GOARCH=wasm)
"use strict";
const goroot = require("child_process").execSync("go env GOROOT").toString().trim();
const { PGlite } = require("@electric-sql/pglite");

globalThis.weftOpenDatabase = (id) => PGlite.create();
globalThis.require = require;
globalThis.fs = require("fs");
globalThis.path = require("path");
globalThis.TextEncoder = require("util").TextEncoder;
globalThis.TextDecoder = require("util").TextDecoder;
globalThis.performance ??= require("performance");
globalThis.crypto ??= require("crypto");
require(goroot + "/lib/wasm/wasm_exec");

const go = new Go();
go.argv = process.argv.slice(2);
go.env = Object.assign({ TMPDIR: require("os").tmpdir() }, process.env);
go.exit = process.exit;
WebAssembly.instantiate(fs.readFileSync(process.argv[2]), go.importObject).then((result) => {
	process.on("exit", (code) => {
		if (code === 0 && !go.exited) {
			go._pendingEvent = { id: 0 };
			go._resume();
		}
	});
	return go.run(result.instance);
}).catch((err) => {
	console.error(err);
	process.exit(1);
});
