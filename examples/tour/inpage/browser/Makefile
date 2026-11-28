# The tour as one page: the web app, the shell wasm, and the stack, served from site/.
#   make serve      then open http://localhost:8100/
# The web build needs the private @kevlarcon packages (see the tour README for the
# CODEARTIFACT_AUTH_TOKEN), and core's shell wasm: `make wasm` in the core checkout.
WEB := ../../web
CORE := ../../../..

site/stack.wasm: $(shell find .. -name '*.go' -not -name '*_test.go')
	mkdir -p site
	GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o $@ .

webbuild/index.html: $(shell find $(WEB)/src $(CORE)/web/src -type f) $(CORE)/web/public/shell.wasm
	cd $(WEB) && npm run build -- --outDir $(CURDIR)/webbuild --emptyOutDir

site: webbuild/index.html site/stack.wasm
	cp -R webbuild/. site/
	cp pglite-proxy.js pglite-worker.js stack-worker.js boot.js site/
	# boot.js goes first and starts the app once the stack is up: the app's script
	# is held under a type the browser does not run.
	sed -i.bak -e 's#<head>#<head><script src="/boot.js"></script>#' -e 's#<script type="module" crossorigin src=#<script type="text/weft-app" src=#' site/index.html && rm site/index.html.bak

serve: site
	python3 serve.py 8100

.PHONY: site serve
