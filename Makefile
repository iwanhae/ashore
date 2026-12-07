.PHONY: build release

# Build the local binary and ad-hoc sign it on macOS.
build:
	./scripts/build-darwin.sh

# Tag main and push the tag. GitHub Actions builds and publishes the release.
# The next version is inferred from Conventional Commits unless VERSION=vX.Y.Z is set.
release:
	./scripts/release.sh
