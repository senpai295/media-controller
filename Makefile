SHELL := /bin/sh

BINARY_NAME   := media-controller
DIST_DIR      := dist
LINUX_DIR     := $(DIST_DIR)/linux
WIN_DIR       := $(DIST_DIR)/windows
ICO_FILE      := assets/media-controller.ico
SYSO_FILE     := rsrc_windows_amd64.syso

MEDIAART_DIR  := tools/mediaart
MEDIAART_EXE  := mediaart.exe

GOOS_LINUX    ?= linux
GOARCH_LINUX  ?= amd64
GOOS_WIN      ?= windows
GOARCH_WIN    ?= amd64

GOPATHTools   := $(shell go env GOPATH)/bin
RSRC          := $(if $(wildcard $(GOPATHTools)/rsrc),$(GOPATHTools)/rsrc,$(shell command -v rsrc 2>/dev/null))
DOTNET        := $(shell command -v dotnet 2>/dev/null)

LDFLAGS_BASE  := -s -w
LDFLAGS_GUI   := -s -w -H=windowsgui

.PHONY: all check vet test linux windows windows-gui icon mediaart clean dist-clean run run-headless list-files

all: linux windows windows-gui

check: vet list-files

vet:
	GOOS=$(GOOS_LINUX) GOARCH=$(GOARCH_LINUX) go vet ./...
	GOOS=$(GOOS_WIN) GOARCH=$(GOARCH_WIN) go vet ./...

test:
	go test ./...

list-files:
	@echo "--- Linux ---"
	@GOOS=$(GOOS_LINUX) GOARCH=$(GOARCH_LINUX) go list -f '{{.Name}}: {{.GoFiles}}' . ./internal/ws
	@echo "--- Windows 11 ---"
	@GOOS=$(GOOS_WIN) GOARCH=$(GOARCH_WIN) go list -f '{{.Name}}: {{.GoFiles}}' . ./internal/ws

# Generates the .syso icon resource. Skipped if the .ico is missing; fails if
# the .ico exists but rsrc is not installed.
icon:
	@if [ ! -f "$(ICO_FILE)" ]; then \
		echo "Missing $(ICO_FILE); skipping $(SYSO_FILE) generation."; \
	elif [ -z "$(RSRC)" ]; then \
		echo "rsrc not found; install with: go install github.com/akavel/rsrc@latest"; \
		exit 1; \
	else \
		"$(RSRC)" -ico "$(ICO_FILE)" -o "$(SYSO_FILE)"; \
	fi

# Builds the Windows cover-art helper into dist/windows/. Skipped (not failed)
# if the .NET SDK is missing, so Linux and Go-only Windows builds still work.
mediaart:
	@mkdir -p "$(WIN_DIR)"
	@if [ -z "$(DOTNET)" ]; then \
		echo "dotnet not found; skipping $(MEDIAART_EXE). Install the .NET 8 SDK to build the cover-art helper."; \
	else \
		dotnet publish "$(MEDIAART_DIR)/mediaart.csproj" -c Release -r win-x64 --self-contained false \
			-p:PublishSingleFile=true -p:DebugType=None -o "$(WIN_DIR)" && \
		rm -f "$(WIN_DIR)/mediaart.pdb"; \
	fi

linux:
	@mkdir -p "$(LINUX_DIR)"
	GOOS=$(GOOS_LINUX) GOARCH=$(GOARCH_LINUX) CGO_ENABLED=0 \
		go build -trimpath -ldflags="$(LDFLAGS_BASE)" -o "$(LINUX_DIR)/$(BINARY_NAME)" .

windows: icon mediaart
	@mkdir -p "$(WIN_DIR)"
	GOOS=$(GOOS_WIN) GOARCH=$(GOARCH_WIN) CGO_ENABLED=0 \
		go build -trimpath -ldflags="$(LDFLAGS_BASE)" -o "$(WIN_DIR)/$(BINARY_NAME).exe" .
	@cp -f mini.ps1 "$(WIN_DIR)/mini.ps1" 2>/dev/null || true


run:
	go run .

run-headless:
	go run . -no-mini

clean:
	rm -f "$(SYSO_FILE)"
	rm -rf "$(MEDIAART_DIR)/bin" "$(MEDIAART_DIR)/obj"

dist-clean: clean
	rm -rf "$(DIST_DIR)"