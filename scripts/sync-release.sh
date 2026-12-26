#!/usr/bin/env bash
# 把指定 tag 的 Release 附件和更新清单（latest.json / preview.json / CHANGELOG.md.gz）
# 同步到 S3 兼容对象存储。CI 发版后由 sync-rustfs job 调用，也可以手动执行：
#   TAG=v1.2.3 GH_TOKEN=... RUSTFS_ENDPOINT=... RUSTFS_BUCKET=... \
#   RUSTFS_ACCESS_KEY_ID=... RUSTFS_SECRET_ACCESS_KEY=... \
#   [WEFT_PUBLIC_BASE=...] [WEFT_SITE_URL=...] bash scripts/sync-release.sh
set -euo pipefail

: "${TAG:?缺少 TAG}"
: "${GH_TOKEN:?缺少 GH_TOKEN}"
: "${RUSTFS_ENDPOINT:?缺少 RUSTFS_ENDPOINT}"
: "${RUSTFS_BUCKET:?缺少 RUSTFS_BUCKET}"
: "${RUSTFS_ACCESS_KEY_ID:?缺少 RUSTFS_ACCESS_KEY_ID}"
: "${RUSTFS_SECRET_ACCESS_KEY:?缺少 RUSTFS_SECRET_ACCESS_KEY}"

VER="${TAG#v}"
WORK="$(mktemp -d)"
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
BASE="${WEFT_PUBLIC_BASE:-}"
if [ -z "$BASE" ]; then
  BASE="${RUSTFS_ENDPOINT%/}/${RUSTFS_BUCKET}"
fi
BASE="${BASE%/}"
if [ -n "${WEFT_SITE_URL:-}" ]; then
  RELEASE_URL="${WEFT_SITE_URL%/}/changelog.html#$TAG"
elif [ -n "${WEFT_PUBLIC_BASE:-}" ]; then
  RELEASE_URL="${WEFT_PUBLIC_BASE%/}/changelog.html#$TAG"
else
  RELEASE_URL="${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-}/releases/tag/$TAG"
fi

PRERELEASE=false
case "$TAG" in *-*) PRERELEASE=true ;; esac

python3 scripts/gen-update-manifest.py \
  --assets-dir "$WORK/assets" --tag "$TAG" --version "$VER" \
  --base-url "$BASE" --published-at "$PUBLISHED" \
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

# 附件按版本放独立目录，先传完文件再传清单，客户端不会读到半套文件。
python3 scripts/upload-rustfs.py \
  --endpoint "$RUSTFS_ENDPOINT" --bucket "$RUSTFS_BUCKET" \
  --assets-dir "$WORK/assets" --assets-prefix "releases/$VER" \
  --put "$WORK/CHANGELOG.md.gz" --put "$WORK/latest.json" --put "$WORK/preview.json"
echo "已同步 $TAG 和更新记录到对象存储"
rm -rf "$WORK"
