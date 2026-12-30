# App sources only. Each service and the media helper have their own main.swift.
MAC_DIR ?= .
MAC_APP_DIRS := app browser developer engine page rendering settings shared storage
MAC_APP_SOURCES := $(foreach dir,$(MAC_APP_DIRS),$(wildcard $(MAC_DIR)/$(dir)/*.swift))
MAC_TEST_SOURCES := $(MAC_APP_SOURCES) $(wildcard $(MAC_DIR)/test/smoke/*.swift $(MAC_DIR)/test/smoke/*/*.swift)

# Check signing targets before they overwrite an existing bundle.
.PHONY: check-mac-identity
check-mac-identity:
ifeq ($(filter-out -,$(MAC_IDENTITY)),)
	$(error MAC_IDENTITY must specify a signing identity. Run 'security find-identity -v -p codesigning' and export MAC_IDENTITY with your Apple Development identity hash)
endif
