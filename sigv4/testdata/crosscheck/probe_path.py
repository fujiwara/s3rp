#!/usr/bin/env python3
"""Probe which canonical path an S3 endpoint accepts a signature over.

Companion to docs/sigv4-canonicalization.md ("The path"). Each path token
of generate_emulator.py is requested as a key, signed over each of that
generator's forms of the path (s3, as-sent, keep-escapes, double), and the
endpoint's verdict is printed: "accepted" when the signature passed,
"refused" for SignatureDoesNotMatch. The request line is written as given,
with no client in between to escape it. The requests are GETs of keys that
do not exist, so nothing is written.

With --vectors the requests of a file generate_emulator.py wrote are sent
again, each signed in the form it was, and the endpoint's verdict is
compared with the emulator's. Those include PUTs of empty objects under
"k/", which are left in the bucket.

    # Amazon S3, credentials from the environment:
    eval "$(aws configure export-credentials --format env)"
    python3 probe_path.py --bucket my-test-bucket --region ap-northeast-1
    python3 probe_path.py --bucket my-test-bucket --region ap-northeast-1 \\
        --vectors emulator.json

    # the bucket in the host name instead of the path:
    python3 probe_path.py --bucket my-test-bucket --region ap-northeast-1 --virtual
"""

import argparse
import datetime
import hashlib
import hmac
import json
import os
import re
import socket
import ssl
import sys

from generate_emulator import EMPTY_SHA256, FORMS, PATH_TOKENS

# what a single token cannot show: segments that a normalizing signer
# would remove or merge
EXTRA_PATHS = ["a//b", "a/./b", "a/../b", "a/"]


def hmac_sha256(key, msg):
    return hmac.new(key, msg.encode(), hashlib.sha256).digest()


def sign(method, canonical_path, query, host, region, creds, now):
    akid, secret, token = creds
    amz_date = now.strftime("%Y%m%dT%H%M%SZ")
    day = now.strftime("%Y%m%d")
    scope = f"{day}/{region}/s3/aws4_request"
    signed = [("host", host), ("x-amz-content-sha256", EMPTY_SHA256), ("x-amz-date", amz_date)]
    if token:
        signed.append(("x-amz-security-token", token))
    names = ";".join(k for k, _ in signed)
    canonical = "\n".join([method, canonical_path, query]
                          + [f"{k}:{v}" for k, v in signed] + ["", names, EMPTY_SHA256])
    to_sign = "\n".join(["AWS4-HMAC-SHA256", amz_date, scope, hashlib.sha256(canonical.encode()).hexdigest()])
    key = ("AWS4" + secret).encode()
    for part in (day, region, "s3", "aws4_request"):
        key = hmac_sha256(key, part)
    signature = hmac.new(key, to_sign.encode(), hashlib.sha256).hexdigest()
    headers = [("Authorization", f"AWS4-HMAC-SHA256 Credential={akid}/{scope}, "
                                 f"SignedHeaders={names}, Signature={signature}")]
    return headers + [(k, v) for k, v in signed if k != "host"]


def send(tls, host, method, uri, headers):
    head = f"{method} {uri} HTTP/1.1\r\nHost: {host}\r\n"
    for k, v in headers:
        head += f"{k}: {v}\r\n"
    head += "Content-Length: 0\r\nConnection: close\r\n\r\n"
    with socket.create_connection((host, 443), timeout=15) as raw:
        with tls.wrap_socket(raw, server_hostname=host) as conn:
            conn.sendall(head.encode())
            buf = b""
            while chunk := conn.recv(65536):
                buf += chunk
    text = buf.decode("utf-8", "replace")
    status = int(text.split(" ", 2)[1])
    code = re.search(r"<Code>([^<]*)</Code>", text)
    return status, code.group(1) if code else ""


def verdict(status, code):
    if status == 403 and code == "SignatureDoesNotMatch":
        return "refused"
    if status in (200, 204) or (status == 404 and code == "NoSuchKey"):
        return "accepted"
    return f"{status} {code}".strip()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--bucket", required=True)
    ap.add_argument("--region", required=True)
    ap.add_argument("--endpoint", help="host name of the endpoint; default: Amazon S3 of the region")
    ap.add_argument("--virtual", action="store_true", help="the bucket in the host name")
    ap.add_argument("--vectors", help="a file of generate_emulator.py to send again and compare")
    args = ap.parse_args()

    creds = (os.environ["AWS_ACCESS_KEY_ID"], os.environ["AWS_SECRET_ACCESS_KEY"],
             os.environ.get("AWS_SESSION_TOKEN", ""))
    endpoint = args.endpoint or f"s3.{args.region}.amazonaws.com"
    host = f"{args.bucket}.{endpoint}" if args.virtual else endpoint
    base = "" if args.virtual else f"/{args.bucket}"
    tls = ssl.create_default_context()

    def ask(method, path, query, form):
        now = datetime.datetime.now(datetime.timezone.utc)
        headers = sign(method, FORMS[form](path), query, host, args.region, creds, now)
        return verdict(*send(tls, host, method, path + ("?" + query if query else ""), headers))

    if args.vectors:
        with open(args.vectors) as f:
            doc = json.load(f)
        differ = 0
        for v in doc["vectors"]:
            form = "-".join(v["name"].split("-")[2:-1])
            uri = base + v["uri"][v["uri"].index("/", 1):]
            path, _, query = uri.partition("?")
            got = ask(v["method"], path, query, form)
            if got != v["verdict"]:
                differ += 1
                print(f"{v['method']} {uri} signed {form}: emulator {v['verdict']}, endpoint {got}")
        print(f"{len(doc['vectors'])} vectors of {doc['emulator_version']}: {differ} differ")
        sys.exit(1 if differ else 0)

    print(f"{'path':<24} " + " ".join(f"{f:<28}" for f in FORMS))
    for token in PATH_TOKENS + EXTRA_PATHS:
        if token == "":
            continue
        path = f"{base}/k/{token}"
        cells = []
        for form, canonicalize in FORMS.items():
            cells.append(f"{ask('GET', path, '', form)} {canonicalize(path)[len(base) + 3:]}")
        print(f"{token:<24} " + " ".join(f"{c:<28}" for c in cells))


if __name__ == "__main__":
    main()
