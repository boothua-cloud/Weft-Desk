#!/usr/bin/env python3
"""上传发布附件和更新清单到 S3 兼容对象存储。

凭证从环境变量 RUSTFS_ACCESS_KEY_ID / RUSTFS_SECRET_ACCESS_KEY 读取，
端点和桶名由调用方传入（CI 里来自仓库 Variables），脚本不写死任何地址。
"""

import argparse
import datetime
import hashlib
import hmac
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

CONTENT_TYPES = {
    ".json": "application/json; charset=utf-8",
    ".gz": "application/gzip",
    ".txt": "text/plain; charset=utf-8",
    ".md": "text/markdown; charset=utf-8",
    ".html": "text/html; charset=utf-8",
    ".dmg": "application/x-apple-diskimage",
    ".rpm": "application/x-rpm",
    ".deb": "application/vnd.debian.binary-package",
}


def content_type_for(name):
    if name == "SHA256SUMS":
        return "text/plain; charset=utf-8"
    return CONTENT_TYPES.get(Path(name).suffix.lower(), "application/octet-stream")


def describe_error(exc):
    # 连接被中途掐断时错误响应体可能读不出来，别让日志函数把整个上传打断
    if not isinstance(exc, urllib.error.HTTPError):
        return str(exc)
    try:
        return exc.read()[:300].decode("utf-8", "replace")
    except Exception:
        return f"HTTP {exc.code}（响应体读取失败）"


class RustFS:
    def __init__(self, endpoint, bucket, ak, sk, region="us-east-1"):
        self.endpoint = endpoint.rstrip("/")
        self.host = urllib.parse.urlsplit(self.endpoint).netloc
        self.bucket = bucket
        self.ak = ak
        self.sk = sk
        self.region = region

    def _request(self, method, key, body=b"", headers=None, query=None):
        query = query or {}
        now = datetime.datetime.now(datetime.timezone.utc)
        amzdate = now.strftime("%Y%m%dT%H%M%SZ")
        datestamp = now.strftime("%Y%m%d")
        payload_hash = hashlib.sha256(body).hexdigest()

        canonical_uri = "/" + "/".join(
            urllib.parse.quote(p, safe="-_.~") for p in f"{self.bucket}/{key}".split("/")
        )
        canonical_query = "&".join(
            f"{urllib.parse.quote(k, safe='-_.~')}={urllib.parse.quote(v, safe='-_.~')}"
            for k, v in sorted(query.items())
        )
        signed = {"host": self.host, "x-amz-content-sha256": payload_hash, "x-amz-date": amzdate}
        for k, v in (headers or {}).items():
            signed[k.lower()] = v
        names = sorted(signed)
        canonical_headers = "".join(f"{k}:{signed[k].strip()}\n" for k in names)
        signed_headers = ";".join(names)
        canonical_request = "\n".join(
            [method, canonical_uri, canonical_query, canonical_headers, signed_headers, payload_hash]
        )
        scope = f"{datestamp}/{self.region}/s3/aws4_request"
        string_to_sign = "\n".join(
            [
                "AWS4-HMAC-SHA256",
                amzdate,
                scope,
                hashlib.sha256(canonical_request.encode("utf-8")).hexdigest(),
            ]
        )

        def sign(key_bytes, msg):
            return hmac.new(key_bytes, msg.encode("utf-8"), hashlib.sha256).digest()

        k = sign(("AWS4" + self.sk).encode("utf-8"), datestamp)
        k = sign(k, self.region)
        k = sign(k, "s3")
        k = sign(k, "aws4_request")
        signature = hmac.new(k, string_to_sign.encode("utf-8"), hashlib.sha256).hexdigest()
        signed["authorization"] = (
            f"AWS4-HMAC-SHA256 Credential={self.ak}/{scope}, "
            f"SignedHeaders={signed_headers}, Signature={signature}"
        )

        url = f"{self.endpoint}{canonical_uri}"
        if canonical_query:
            url += "?" + canonical_query
        req = urllib.request.Request(
            url,
            method=method,
            data=body if method in ("PUT", "POST") else None,
            headers=signed,
        )
        with urllib.request.urlopen(req, timeout=300) as resp:
            return resp.status, resp.read()

    def put_with_retry(self, key, body, headers):
        last = None
        for attempt in range(3):
            try:
                return self._request("PUT", key, body, headers)
            except urllib.error.HTTPError:
                raise
            except Exception as exc:  # 网络抖动 / 连接被断开时重试
                last = exc
                time.sleep(2 * (attempt + 1))
        raise RuntimeError(f"上传失败 {key}: {type(last).__name__} {last}")

    def upload(self, key, path, content_type):
        body = Path(path).read_bytes()
        self.put_with_retry(key, body, {"content-type": content_type})


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--endpoint", default=os.environ.get("RUSTFS_ENDPOINT", ""), help="S3 端点，如 https://s3.example.com")
    ap.add_argument("--bucket", default=os.environ.get("RUSTFS_BUCKET", ""), help="桶名")
    ap.add_argument("--assets-dir", default="", help="Release 附件目录，传到 releases/<版本>/")
    ap.add_argument("--assets-prefix", default="", help="附件在桶里的前缀，如 releases/1.2.2")
    ap.add_argument("--put", action="append", default=[], help="上传桶根目录下的文件，可重复")
    args = ap.parse_args()

    ak = os.environ.get("RUSTFS_ACCESS_KEY_ID", "").strip()
    sk = os.environ.get("RUSTFS_SECRET_ACCESS_KEY", "").strip()
    if not ak or not sk:
        sys.exit("缺少 RUSTFS_ACCESS_KEY_ID / RUSTFS_SECRET_ACCESS_KEY")
    if not args.endpoint or not args.bucket:
        sys.exit("缺少 --endpoint / --bucket（或环境变量 RUSTFS_ENDPOINT / RUSTFS_BUCKET）")

    fs = RustFS(args.endpoint, args.bucket, ak, sk)
    count = 0
    failed = []
    targets = []
    if args.assets_dir:
        prefix = args.assets_prefix.strip("/")
        if not prefix:
            sys.exit("--assets-prefix 不能为空")
        for path in sorted(Path(args.assets_dir).iterdir()):
            if path.is_file():
                targets.append((f"{prefix}/{path.name}", path))
    for item in args.put:
        path = Path(item)
        if not path.is_file():
            print(f"跳过不存在的文件 {item}")
            continue
        targets.append((path.name, path))
    for key, path in targets:
        try:
            fs.upload(key, path, content_type_for(path.name))
        except Exception as exc:  # 单个文件失败不中断，清单仍要更新
            print(f"FAIL {key}: {type(exc).__name__} {describe_error(exc)}")
            failed.append(key)
            continue
        print(f"200 {key} ({path.stat().st_size} bytes)", flush=True)
        count += 1
    print(f"已上传 {count} 个文件到 {args.bucket} ({args.endpoint})")
    if failed:
        sys.exit(f"{len(failed)} 个文件上传失败：{', '.join(failed)}")


if __name__ == "__main__":
    main()
