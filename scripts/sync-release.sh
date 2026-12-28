#!/usr/bin/env bash
# 把指定 tag 的 Release 附件和更新清单（latest.json / preview.json / CHANGELOG.md.gz）
# 同步到 CNB 公开仓库的 Release 附件。CI 发版后由 sync-cnb job 调用，也可以手动执行：
#   TAG=v1.2.5 GH_TOKEN=... CNB_REPO=owner/repo CNB_TOKEN=... \
#   [WEFT_PUBLIC_BASE=https://example.com/weft] [WEFT_SITE_URL=...] \
#   bash scripts/sync-release.sh
set -euo pipefail

: "${TAG:?缺少 TAG}"
: "${GH_TOKEN:?缺少 GH_TOKEN}"
: "${CNB_REPO:?缺少 CNB_REPO}"
: "${CNB_TOKEN:?缺少 CNB_TOKEN}"

VER="${TAG#v}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/assets"

gh release download "$TAG" --dir "$WORK/assets"
ls -la "$WORK/assets"

: > "$WORK/notes.md"
if [ -f CHANGELOG.md ]; then
  awk -v v="$VER" '
    index($0, "## [" v "]") == 1 { on = 1; next }
    on && index($0, "## [") == 1 { exit }
    on { print }
  ' CHANGELOG.md > "$WORK/notes.md"
fi

PUBLISHED="$(gh release view "$TAG" --json publishedAt -q .publishedAt)"
if [ -n "${WEFT_SITE_URL:-}" ]; then
  RELEASE_URL="${WEFT_SITE_URL%/}/changelog.html#$TAG"
elif [ -n "${WEFT_PUBLIC_BASE:-}" ]; then
  RELEASE_URL="${WEFT_PUBLIC_BASE%/}/changelog.html#$TAG"
else
  RELEASE_URL="${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-}/releases/tag/$TAG"
fi

PRERELEASE=false
case "$TAG" in *-*) PRERELEASE=true ;; esac
URL_TEMPLATE="https://cnb.cool/${CNB_REPO}/-/releases/download/{tag}/{name}"

python3 scripts/gen-update-manifest.py \
  --assets-dir "$WORK/assets" --tag "$TAG" --version "$VER" \
  --base-url "${WEFT_PUBLIC_BASE:-https://cnb.cool/$CNB_REPO}" \
  --url-template "$URL_TEMPLATE" --published-at "$PUBLISHED" \
  --notes-file "$WORK/notes.md" --release-url "$RELEASE_URL" \
  --prerelease "$PRERELEASE" --out "$WORK/manifest.json"
cat "$WORK/manifest.json"

# 预览版只更新 preview；正式版同时更新 latest 和 preview，
# 免得开着预览通道的机器还停在旧 rc 上。
if [ "$PRERELEASE" = "true" ]; then
  cp "$WORK/manifest.json" "$WORK/preview.json"
else
  cp "$WORK/manifest.json" "$WORK/latest.json"
  cp "$WORK/manifest.json" "$WORK/preview.json"
fi

gzip -9 -c CHANGELOG.md > "$WORK/CHANGELOG.md.gz" 2>/dev/null || : > "$WORK/CHANGELOG.md.gz"

# 预览版只有 preview.json，没有 latest.json：别把不存在的清单传进去（脚本会直接退出）
PUT_ARGS=(--put "$WORK/CHANGELOG.md.gz" --put "$WORK/preview.json")
if [ -f "$WORK/latest.json" ]; then
  PUT_ARGS+=(--put "$WORK/latest.json")
fi
python3 scripts/sync-cnb.py \
  --repo "$CNB_REPO" --token "$CNB_TOKEN" --tag "$TAG" \
  --prerelease "$PRERELEASE" --notes-file "$WORK/notes.md" \
  --assets-dir "$WORK/assets" \
  "${PUT_ARGS[@]}"
echo "已同步 $TAG 和更新记录到 CNB"
