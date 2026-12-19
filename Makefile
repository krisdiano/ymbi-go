SHELL := /bin/bash
GO ?= go
DATE ?= $(shell date +%Y%m%d)
OUT := output
PLATFORM := $(shell $(GO) env GOHOSTOS GOHOSTARCH | paste -sd- -)
NAME := ymbi-go-$(PLATFORM)-$(DATE)
PACKAGE := $(OUT)/$(NAME)

.PHONY: release deploy install upgrade status logs build test smoke

release:
	@test "$$($(GO) env GOOS GOARCH | paste -sd- -)" = "$(PLATFORM)" || { echo '请清除 GOOS 和 GOARCH，使用本机环境编译'; exit 1; }
	mkdir -p $(PACKAGE)
	CGO_ENABLED=1 $(GO) build -trimpath -ldflags="-s -w" -o $(PACKAGE)/ymbi-go ./cmd/server
	cp deploy/Makefile deploy/install.sh deploy/ymbi-go.service configs/accounts.example.yaml $(PACKAGE)/
	sed 's|../data/sales.duckdb|/var/lib/ymbi-go/sales.duckdb|' configs/config.yaml > $(PACKAGE)/config.example.yaml
	COPYFILE_DISABLE=1 tar -czf $(PACKAGE).tar.gz -C $(OUT) $(NAME)/{ymbi-go,ymbi-go.service,Makefile,install.sh,config.example.yaml,accounts.example.yaml}
	@echo $(PACKAGE).tar.gz

# Only the installation step needs root. Build with the caller's Go toolchain and cache.
deploy install upgrade: release
	@test "$$(uname -s)" = Linux || { echo '请在目标 Linux 服务器部署'; exit 1; }
	sudo make -C "$(PACKAGE)" deploy ORIGIN="$$ORIGIN"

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
