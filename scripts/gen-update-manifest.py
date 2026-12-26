#!/usr/bin/env python3
"""生成自建更新源的静态清单（latest.json / preview.json）。

由 .github/workflows/build.yml 在发布完成后调用：扫描 Release 附件目录，
算出每个文件的大小和 sha256，再按页面下载用的公共地址拼出 URL。

用法示例：
  python3 scripts/gen-update-manifest.py \
    --assets-dir assets --tag v1.2.2 --version 1.2.2 \
    --base-url https://weft.example.com/download \
    --url-template 'https://cnb.cool/org/repo/-/releases/download/{tag}/{name}' \
    --published-at 2026-12-26T13:15:48Z \
    --notes-file notes.md --release-url https://weft.example.com/releases/v1.2.2 \
    --prerelease false --out latest.json

不传 --url-template 时按旧格式 `<base-url>/releases/<version>/<文件名>` 拼。
"""

import argparse
import hashlib
import json
import os
import sys
from urllib.parse import quote


def sha256_of(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def parse_bool(v):
    return str(v).strip().lower() in ("1", "true", "yes", "on")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--assets-dir", required=True)
    ap.add_argument("--tag", required=True)
    ap.add_argument("--version", required=True)
    ap.add_argument("--base-url", required=True)
    ap.add_argument("--url-template", default="", help="附件地址模板，支持 {tag} {version} {name}；不传按 base-url 拼")
    ap.add_argument("--published-at", default="")
    ap.add_argument("--notes-file", default="")
    ap.add_argument("--release-url", default="")
    ap.add_argument("--prerelease", default="false")
    ap.add_argument("--out", required=True)
    args = ap.parse_args()

    base = args.base_url.rstrip("/")
    if not base:
        sys.exit("base-url 不能为空")

    notes = ""
    if args.notes_file and os.path.exists(args.notes_file):
        with open(args.notes_file, encoding="utf-8") as f:
            notes = f.read().strip()

    assets = []
    for name in sorted(os.listdir(args.assets_dir)):
        path = os.path.join(args.assets_dir, name)
        if not os.path.isfile(path) or name == "SHA256SUMS":
            continue
        if args.url_template:
            url = (
                args.url_template.replace("{tag}", args.tag)
                .replace("{version}", args.version)
                .replace("{name}", quote(name))
            )
        else:
            url = f"{base}/releases/{args.version}/{quote(name)}"
        assets.append(
            {
                "name": name,
                "url": url,
                "size": os.path.getsize(path),
                "sha256": sha256_of(path),
            }
        )
    if not assets:
        sys.exit(f"附件目录里没有文件：{args.assets_dir}")

    prerelease = parse_bool(args.prerelease)
    manifest = {
        "schema": 1,
        "tag": args.tag,
        "version": args.version,
        "channel": "preview" if prerelease else "stable",
        "prerelease": prerelease,
        "publishedAt": args.published_at,
        "notes": notes,
        "releaseUrl": args.release_url,
        "assets": assets,
    }
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(manifest, f, ensure_ascii=False, indent=2)
        f.write("\n")
    print(f"{args.out}: {len(assets)} 个附件，{args.tag}")


if __name__ == "__main__":
    main()
