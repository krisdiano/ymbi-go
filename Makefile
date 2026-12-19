SHELL := /bin/bash
.DEFAULT_GOAL := build
GO ?= go
DATE ?= $(shell date +%Y%m%d)
OUT := output
STAGE := $(OUT)/release
NAME = ymbi-go-$(shell $(GO) env GOHOSTOS GOHOSTARCH | paste -sd- -)-$(DATE)

.PHONY: build stage release deploy install upgrade status logs test smoke

# Local installation needs only the native executable and server configuration.
stage:
	@test "$$($(GO) env GOOS GOARCH)" = "$$($(GO) env GOHOSTOS GOHOSTARCH)" || { echo '请清除 GOOS 和 GOARCH，使用本机环境编译'; exit 1; }
	mkdir -p $(STAGE)
	CGO_ENABLED=1 $(GO) build -trimpath -ldflags="-s -w" -o $(STAGE)/ymbi-go ./cmd/server
	sed 's|../data/sales.duckdb|/var/lib/ymbi-go/sales.duckdb|' configs/config.yaml > $(STAGE)/config.example.yaml

deploy install upgrade: stage
	@test "$$(uname -s)" = Linux || { echo '请在目标 Linux 服务器部署'; exit 1; }
	sudo bash deploy/install.sh "$(abspath $(STAGE))" "$$ORIGIN"

# Only an explicit release request creates a portable archive for the same platform.
release: stage
	mkdir -p $(OUT)/$(NAME)
	cp $(STAGE)/ymbi-go $(STAGE)/config.example.yaml deploy/Makefile deploy/install.sh deploy/ymbi-go.service configs/accounts.example.yaml $(OUT)/$(NAME)/
	COPYFILE_DISABLE=1 tar -czf $(OUT)/$(NAME).tar.gz -C $(OUT) $(NAME)/{ymbi-go,ymbi-go.service,Makefile,install.sh,config.example.yaml,accounts.example.yaml}
	@echo $(OUT)/$(NAME).tar.gz

status logs:
	$(MAKE) -C deploy $@

build:
	CGO_ENABLED=1 $(GO) build -o $(OUT)/ymbi-go ./cmd/server

test:
	$(GO) test ./...
	$(GO) vet ./...

smoke: build
	python3 tests/smoke.py
	python3 tests/sql_query_smoke.py
