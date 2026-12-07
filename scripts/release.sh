#!/bin/sh
# Tag the current main commit and wait until GitHub Actions publishes the release.
# VERSION=vX.Y.Z chooses the tag. Otherwise the next version is inferred from
# Conventional Commits since the latest semver tag:
#   - `<type>[scope]!:` or `BREAKING CHANGE:` / `BREAKING-CHANGE:` -> major
#   - `feat[scope]:` -> minor
#   - anything else -> patch
# Pass --next-version to print the computed version without tagging or pushing.
set -eu

die() {
	printf 'release: %s\n' "$1" >&2
	exit 1
}

infer_bump() {
	range=$1
	if git log --format=%s "$range" | grep -Eq '^[a-z]+(\([^)]+\))?!:' ||
		git log --format=%B "$range" | grep -Eq '^BREAKING[ -]CHANGE:'; then
		printf 'major\n'
	elif git log --format=%s "$range" | grep -Eq '^feat(\([^)]+\))?:'; then
		printf 'minor\n'
	else
		printf 'patch\n'
	fi
}

compute_version() {
	if [ -n "${VERSION:-}" ]; then
		version=$VERSION
		printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || die "VERSION must look like v1.2.3"
		bump=override
		latest=
		return
	fi

	current=$(git tag --points-at HEAD | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1 || true)
	[ -z "$current" ] || die "HEAD is already $current. Pass VERSION=vX.Y.Z to tag it again"
	latest=$(git tag -l --merged HEAD --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1 || true)
	if [ -z "$latest" ]; then
		version=v0.1.0
		bump=initial
		return
	fi

	rest=${latest#v}
	major=${rest%%.*}
	rest=${rest#*.}
	minor=${rest%%.*}
	patch=${rest#*.}

	bump=$(infer_bump "${latest}..HEAD")
	case "$bump" in
	major)
		version="v$((major + 1)).0.0"
		;;
	minor)
		version="v${major}.$((minor + 1)).0"
		;;
	patch)
		version="v${major}.${minor}.$((patch + 1))"
		;;
	*)
		die "unexpected bump: $bump"
		;;
	esac
}

mode=release
if [ "$#" -gt 1 ]; then
	die "usage: $0 [--next-version]"
elif [ "$#" -eq 1 ]; then
	case "$1" in
	--next-version)
		mode=next-version
		;;
	*)
		die "unknown argument: $1"
		;;
	esac
fi

if [ "$mode" = "next-version" ]; then
	compute_version
	printf '%s\n' "$version"
	exit 0
fi

cd "$(dirname "$0")/.."

command -v gh >/dev/null 2>&1 || die "gh is not installed"
gh auth status >/dev/null 2>&1 || die "gh is not logged in"

branch=$(git symbolic-ref --short HEAD 2>/dev/null) || die "checkout a branch before releasing"
[ "$branch" = "main" ] || die "release from main (current branch is $branch)"
[ -z "$(git status --porcelain)" ] || die "working tree is not clean"

git fetch origin main --tags --quiet
behind=$(git rev-list --count HEAD..origin/main)
[ "$behind" -eq 0 ] || die "main is behind origin/main. Pull before releasing"

compute_version

if git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
	die "tag $version already exists"
fi
if git ls-remote --tags origin "refs/tags/$version" | grep -q .; then
	die "tag $version already exists on origin"
fi

if [ -n "$latest" ]; then
	printf 'Tagging %s (from %s, bump: %s)\n' "$version" "$latest" "$bump"
else
	printf 'Tagging %s (%s)\n' "$version" "$bump"
fi
git tag -a "$version" -m "Release $version"
if ! git push origin HEAD "$version"; then
	git tag -d "$version"
	exit 1
fi

sha=$(git rev-parse HEAD)
run_id=
i=0
while [ "$i" -lt 30 ]; do
	run_id=$(gh run list --workflow=release.yml --commit "$sha" --json databaseId,event,headBranch --jq "[.[] | select(.event==\"push\" and .headBranch==\"$version\")][0].databaseId")
	if [ -n "$run_id" ] && [ "$run_id" != "null" ]; then
		break
	fi
	run_id=
	i=$((i + 1))
	sleep 2
done
[ -n "$run_id" ] || die "the release workflow did not start for $version"

printf 'Waiting for GitHub Actions run %s\n' "$run_id"
if ! gh run watch "$run_id" --exit-status; then
	url=$(gh run view "$run_id" --json url --jq .url)
	die "release workflow failed: $url"
fi

url=$(gh release view "$version" --json url --jq .url)
printf 'Released %s\n%s\n' "$version" "$url"
