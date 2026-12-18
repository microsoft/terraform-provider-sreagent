# Copyright Microsoft Corporation 2026
# SPDX-License-Identifier: MIT

BINARY_NAME := terraform-provider-sreagent
ifeq ($(OS),Windows_NT)
	BINARY_EXT := .exe
endif

.PHONY: build install fmt lint generate test check check-quick check-fix deps dev-overrides install-hooks testacc

check:
	go run -C tools ./cmd/providertool check

check-quick:
	go run -C tools ./cmd/providertool check -quick

check-fix:
	go run -C tools ./cmd/providertool check -fix

deps:
	go run -C tools ./cmd/providertool check -deps

dev-overrides:
	go run -C tools ./cmd/providertool dev-overrides -build

install-hooks:
	go run -C tools ./cmd/providertool install-hooks

build:
	go build -o $(BINARY_NAME)$(BINARY_EXT) .

install:
	go install .

fmt:
	gofmt -s -w .
	terraform fmt -recursive examples/

lint:
	golangci-lint run ./...
	go mod tidy -diff
	terraform fmt -check -recursive examples/

generate:
	cd tools && go generate ./...

test:
	go vet ./...
	go test -v -count=1 ./...

# Requires a POSIX shell (inline env syntax does not run in cmd.exe or PowerShell).
testacc:
	TF_ACC=1 go test -v -count=1 -timeout 60m ./...
