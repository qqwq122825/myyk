.PHONY: build test compare ui-check ui-local ui-smoke panel-build
build:
	mkdir -p bin
	go build -trimpath -o bin/ ./cmd/...
panel-build:
	./scripts/panel-build.sh
test:
	go vet ./...
	go test -race -count=1 ./...
compare:
	./scripts/compare.sh "$(LEGACY)"
ui-check:
	npm --prefix web ci --include=dev --ignore-scripts --no-audit --no-fund
	npm --prefix web run build
	cd web && node --import tsx --test scripts/extract-styles.test.ts
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_ui_*.py' -v
	go test ./cmd/web ./internal/platform ./internal/store
ui-local:
	./scripts/local.sh --ui
ui-smoke:
	python3 scripts/check-ui.py http://127.0.0.1:5174 --assets-dir web/dist
