FRAME_STATUS := frame-status
FRONTEND     := $(FRAME_STATUS)/frontend
NODE_STAMP   := $(FRONTEND)/node_modules/.package-lock.json

FRONTEND_SOURCES := $(shell find $(FRONTEND)/src shared-ui -type f 2>/dev/null) \
	$(FRONTEND)/package.json $(FRONTEND)/vite.config.ts $(FRONTEND)/tsconfig.json

.PHONY: app frontend deps clean

## app: Build the frontend if needed and launch the management desktop app
app: $(FRONTEND)/dist/index.html
	cd $(FRAME_STATUS) && go run .

## frontend: Build the Svelte frontend into frame-status/frontend/dist
frontend: $(FRONTEND)/dist/index.html

## deps: Install frontend dependencies
deps: $(NODE_STAMP)

# npm ci rewrites node_modules/.package-lock.json, so it doubles as a stamp
# that reruns the install only when package-lock.json changes.
$(NODE_STAMP): $(FRONTEND)/package-lock.json
	npm --prefix $(FRONTEND) ci
	@touch $@

$(FRONTEND)/dist/index.html: $(NODE_STAMP) $(FRONTEND_SOURCES)
	npm --prefix $(FRONTEND) run build
	@touch $@

## clean: Remove frontend build output and dependencies
clean:
	rm -rf $(FRONTEND)/dist $(FRONTEND)/.svelte-kit $(FRONTEND)/node_modules
