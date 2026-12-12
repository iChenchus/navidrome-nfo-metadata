.PHONY: test build package clean

PLUGIN_ID := nfo-metadata
WASM_FILE := plugin.wasm

test:
	go test -race ./...

build:
	tinygo build -opt=2 -scheduler=none -no-debug -o $(WASM_FILE) -target wasip1 -buildmode=c-shared .

package: build
	rm -f $(PLUGIN_ID).ndp
	zip -j $(PLUGIN_ID).ndp $(WASM_FILE) manifest.json

clean:
	rm -f $(WASM_FILE) $(PLUGIN_ID).ndp
