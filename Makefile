.PHONY: build test compare ui-check ui-local ui-smoke panel-build help
# Generic Go compilation only; does not package production UI. Keep default behavior.
build:
	mkdir -p bin
	go build -trimpath -o bin/ ./cmd/...
# Formal single-process production artifact: bin/ykgo with embedded UI.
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

help:
	@printf '%s\n' \
	  'ui-local    正式本地真实测试：5174，保留 .local 数据' \
	  'ui-smoke    检查已经启动的 5174 页面/资源契约' \
	  'ui-check    UI 构建、样式、路由与基础测试' \
	  'panel-build 正式部署构建：bin/ykgo，内嵌 UI/API/WS/Worker' \
	  'test        Go vet + race tests' \
	  'build       通用 Go 编译（默认）；不打包正式 UI，不用于发布' \
	  'compare     旧工程兼容对照测试；需要 LEGACY 路径' \
	  '更新        bash /opt/ykgo/src/update.sh；成功后宝塔手动重启' \
	  '部署指南    docs/baota-go.md；不启用自动部署或旧四服务任务'
