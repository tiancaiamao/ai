.PHONY: all build install test test-scenarios smoke origin-check vendor

all: build

build test test-scenarios smoke origin-check vendor:
	$(MAKE) -C 6 $@

install:
	sh scripts/install.sh
