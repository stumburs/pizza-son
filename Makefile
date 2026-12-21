GOOS := linux
GOARCH := amd64
CGO_ENABLED := 0

BUILD_DIR := build
BINARY := $(BUILD_DIR)/pizza-son

LDFLAGS := -s -w

ifneq ($(OS),Windows_NT)
BUILD_ENV = CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH)
CLEAN = rm -rf $(BUILD_DIR)
else
BUILD_ENV = set CGO_ENABLED=$(CGO_ENABLED)&& set GOOS=$(GOOS)&& set GOARCH=$(GOARCH)&&
CLEAN = if exist $(BUILD_DIR) rmdir /S /Q $(BUILD_DIR)
endif

.PHONY: all build clean

all: build

build:
	$(BUILD_ENV) go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/pizza-son/

clean:
	$(CLEAN)
