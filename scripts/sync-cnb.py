#!/usr/bin/env python3
"""把 Release 附件和更新清单上传到 CNB 仓库的 Release 附件。

CNB（cnb.cool）公开仓库的 Release 附件可以匿名下载：
  https://cnb.cool/<org>/<repo>/-/releases/download/<tag>/<文件名>
上传走 OpenAPI（api.cnb.cool），令牌需要 `repo-release:rw` 权限。

每个版本用一个同名 tag 的 Release 存安装包；另有固定 tag `manifests` 的
Release 专门覆盖存放 `latest.json`、`preview.json`、`CHANGELOG.md.gz`，
这样官网和客户端更新源的地址固定不变。

用法示例：
  CNB_REPO=owner/repo CNB_TOKEN=xxx python3 scripts/sync-cnb.py \
    --assets-dir assets --tag v1.2.5 --prerelease false --notes-file notes.md \
    --put latest.json --put preview.json --put CHANGELOG.md.gz
"""

import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

API_BASE = os.environ.get("CNB_API_BASE", "https://api.cnb.cool").rstrip("/")
MANIFESTS_TAG = "manifests"
TARGET_BRANCH = os.environ.get("CNB_TARGET_BRANCH", "main")


class CNBError(RuntimeError):
    pass


def quote_path(value):
    return urllib.parse.quote(str(value), safe="-_.~")


def api_request(method, url, token, payload=None, body=None, content_type=None, timeout=120):
    headers = {
        "Authorization": f"Bearer {token}",
        "Accept": "application/json",
        "User-Agent": "weft-sync",
    }
    if payload is not None:
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        content_type = "application/json"
    if content_type:
        headers["Content-Type"] = content_type
    if body is None and method in ("POST", "PUT", "PATCH"):
        body = b""
    req = urllib.request.Request(url, data=body, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
    except urllib.error.HTTPError as exc:
        try:
            detail = exc.read()[:400].decode("utf-8", "replace")
        except Exception:
            detail = ""
        raise CNBError(f"{method} {url} -> HTTP {exc.code} {detail}".strip()) from exc
    except urllib.error.URLError as exc:
        raise CNBError(f"{method} {url} -> {exc.reason}") from exc
    if not raw:
        return {}
    try:
        return json.loads(raw.decode("utf-8"))
    except Exception:
        return {}


def api_call(method, url, token, payload=None, attempts=3, **kwargs):
    last = None
    for i in range(attempts):
        try:
            return api_request(method, url, token, payload=payload, **kwargs)
        except CNBError as exc:
            last = exc
            msg = str(exc)
            if "HTTP 4" in msg and not any(code in msg for code in ("HTTP 429", "HTTP 408")):
                raise
            if i + 1 < attempts:
                time.sleep(2 * (i + 1))
    raise last


def ensure_release(repo, token, tag, *, name, body, prerelease, make_latest):
    base = f"{API_BASE}/{repo}/-/releases"
    try:
        rel = api_call("GET", f"{base}/tags/{quote_path(tag)}", token)
        if rel.get("id"):
            # 已存在（重跑/覆盖）：同步标题、说明和 latest 标记，不动附件
            patch = {
                "name": name,
                "body": body,
                "prerelease": prerelease,
                "make_latest": "true" if make_latest else "false",
            }
            api_call("PATCH", f"{base}/{quote_path(rel['id'])}", token, payload=patch)
            return rel["id"]
    except CNBError as exc:
        if "HTTP 404" not in str(exc):
            raise
    payload = {
        "tag_name": tag,
        "target_commitish": TARGET_BRANCH,
        "name": name,
        "body": body,
        "draft": False,
        "prerelease": prerelease,
        "make_latest": "true" if make_latest else "false",
    }
    created = api_call("POST", base, token, payload=payload)
    release_id = created.get("id")
    if not release_id:
        raise CNBError(f"创建 Release {tag} 返回里没有 id：{created}")
    return release_id


def put_file(upload_url, path):
    size = path.stat().st_size
    with path.open("rb") as fh:
        req = urllib.request.Request(
            upload_url,
            data=fh,
            method="PUT",
            headers={
                "Content-Length": str(size),
                "Content-Type": "application/octet-stream",
                "User-Agent": "weft-sync",
            },
        )
        try:
            with urllib.request.urlopen(req, timeout=600) as resp:
                resp.read()
        except urllib.error.HTTPError as exc:
            detail = exc.read()[:300].decode("utf-8", "replace")
            raise CNBError(f"PUT {path.name} -> HTTP {exc.code} {detail}".strip()) from exc
        except urllib.error.URLError as exc:
            raise CNBError(f"PUT {path.name} -> {exc.reason}") from exc


def upload_asset(repo, token, release_id, path):
    size = path.stat().st_size
    if size <= 0:
        raise CNBError(f"{path.name} 是空文件")
    url = f"{API_BASE}/{repo}/-/releases/{quote_path(release_id)}/asset-upload-url"
    info = api_call(
        "POST",
        url,
        token,
        payload={"asset_name": path.name, "size": size, "overwrite": True, "ttl": 0},
    )
    upload_url = info.get("upload_url")
    verify_url = info.get("verify_url")
    if not upload_url or not verify_url:
        raise CNBError(f"获取 {path.name} 上传地址失败：{info}")
    put_file(upload_url, path)
    # 确认接口要求带鉴权头；保留 verify_url 自带的查询参数
    api_call("POST", verify_url, token)
    print(f"200 {path.name} ({size} bytes)", flush=True)


def upload_many(repo, token, release_id, files):
    failed = []
    for path in files:
        try:
            upload_asset(repo, token, release_id, path)
        except CNBError as exc:
            print(f"FAIL {path.name}: {exc}", flush=True)
            failed.append(path.name)
    if failed:
        raise CNBError("以下文件上传失败，未更新清单：" + ", ".join(failed))


def prune_assets(repo, token, release_id, keep):
    """删除版本 Release 里不在本次附件清单中的旧文件。

    同名 tag 重发（如产物改名后）会残留过期附件，下载页上会同时出现新旧两套包。
    先传完新文件再清旧文件，避免中途失败时连原有附件都被删掉。
    """
    base = f"{API_BASE}/{repo}/-/releases"
    rel = api_call("GET", f"{base}/{quote_path(release_id)}", token)
    for asset in rel.get("assets") or []:
        name = asset.get("name") or asset.get("path") or ""
        asset_id = asset.get("id")
        if not asset_id or name in keep:
            continue
        api_call("DELETE", f"{base}/{quote_path(release_id)}/assets/{quote_path(asset_id)}", token)
        print(f"已删除过期附件 {name}", flush=True)


def main():
    ap = argparse.ArgumentParser(description="上传发布附件与更新清单到 CNB Release")
    ap.add_argument("--repo", default=os.environ.get("CNB_REPO", ""), help="CNB 仓库，owner/repo")
    ap.add_argument("--token", default=os.environ.get("CNB_TOKEN", ""), help="CNB 访问令牌（repo-release:rw）")
    ap.add_argument("--assets-dir", default="", help="安装包目录，全部上传到该版本的 Release")
    ap.add_argument("--tag", required=True, help="版本 tag，如 v1.2.5")
    ap.add_argument("--prerelease", default="false", help="是否预览版：true/false")
    ap.add_argument("--notes-file", default="", help="Release 说明文件")
    ap.add_argument("--put", action="append", default=[], help="更新清单文件，放到 manifests Release")
    args = ap.parse_args()

    repo = args.repo.strip().strip("/")
    token = args.token.strip()
    if not repo or "/" not in repo:
        sys.exit("缺少 CNB_REPO（owner/repo）或 --repo")
    if not token:
        sys.exit("缺少 CNB_TOKEN 或 --token")
    prerelease = args.prerelease.strip().lower() in ("1", "true", "yes", "on")

    notes = ""
    if args.notes_file and Path(args.notes_file).is_file():
        notes = Path(args.notes_file).read_text(encoding="utf-8").strip()

    # 先把安装包传完整，再更新清单，客户端不会读到半套文件
    if args.assets_dir:
        assets_dir = Path(args.assets_dir)
        files = sorted(p for p in assets_dir.iterdir() if p.is_file())
        if not files:
            sys.exit(f"附件目录为空：{assets_dir}")
        ver = args.tag[1:] if args.tag.startswith("v") else args.tag
        rel_id = ensure_release(
            repo,
            token,
            args.tag,
            name=args.tag,
            body=notes or f"{args.tag}（版本 {ver}）",
            prerelease=prerelease,
            make_latest=not prerelease,
        )
        print(f"Release {args.tag} id={rel_id}", flush=True)
        upload_many(repo, token, rel_id, files)
        prune_assets(repo, token, rel_id, {p.name for p in files})

    manifests = [Path(p) for p in args.put if Path(p).is_file()]
    if args.put and len(manifests) != len(args.put):
        missing = [p for p in args.put if not Path(p).is_file()]
        sys.exit("清单文件不存在：" + ", ".join(missing))
    if manifests:
        mid = ensure_release(
            repo,
            token,
            MANIFESTS_TAG,
            name="更新清单（自动生成）",
            body="官网和客户端更新源读取的 latest.json / preview.json / CHANGELOG.md.gz。",
            prerelease=False,
            make_latest=False,
        )
        print(f"Release {MANIFESTS_TAG} id={mid}", flush=True)
        upload_many(repo, token, mid, manifests)

    print(f"已同步 {args.tag} 到 CNB 仓库 {repo}", flush=True)


if __name__ == "__main__":
    try:
        main()
    except CNBError as exc:
        sys.exit(f"同步失败：{exc}")
