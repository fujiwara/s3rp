#!/usr/bin/env python3
"""Generate SigV4 cross-check vectors judged by the AWS Emulator.

The other generators ask a signer what it signs, and the verifier must
accept it. That shows agreement with clients and says nothing of S3: a
signer handed a path S3 canonicalizes differently signs what S3 refuses,
and a verifier that accepts it agrees with the signer alone. This one asks
the other side. Each request is signed here in one of several forms, sent
to a running AWS Emulator (https://github.com/aws/aws-emulator), and
recorded with what the emulator did with it — "accepted" or "refused"
(SignatureDoesNotMatch). The verifier must give the same verdict.

The forms differ in the canonical path alone, which is where S3's rule was
found to differ from signing the path as sent
(docs/sigv4-canonicalization.md "The path"):

    s3            decoded, then every byte outside the unreserved set and
                  "/" escaped in upper case
    as-sent       the wire form
    keep-escapes  escapes kept as sent, raw bytes escaped
    double        every "%" of the wire form escaped again

Nothing here decides which form is right: the verdict is the emulator's.
The answer is the emulator's and not S3's, and the emulator is released
several times a day, so the nightly generates fresh vectors with the
latest one.

The generator starts the emulator itself, with a home directory of its
own, and stops it:

    python3 generate_emulator.py --emulator /path/to/aws-emulator \\
        --seed 20260815 --count 192 --out emulator.json

The emulator makes the access key and the signing time is the clock's, so
regeneration is not byte-identical.
"""

import argparse
import configparser
import datetime
import hashlib
import hmac
import json
import os
import random
import re
import socket
import ssl
import subprocess
import tempfile
import time
from urllib.parse import quote, unquote_to_bytes

EMPTY_SHA256 = hashlib.sha256(b"").hexdigest()
REGION = "us-east-1"
BUCKET = "crosscheck"

# Wire forms of a path segment: canonical escapes, raw characters, escapes
# in lower case, escaped unreserved characters, an encoded slash, dot
# segments, an empty segment. No NUL: the emulator answers a key holding
# one 400 whatever the signature. No raw "+": the emulator reads it as a
# plus where Amazon S3 reads a space (probe_path.py,
# aws/aws-emulator#780), and the verifier follows S3.
PATH_TOKENS = [
    "photos", "backup-2026", "a", "0", "~user", "_x", "file.txt", "...",
    "..", ".", "", "%20", "%E3%81%82", "%7F", "%25",
    "a%2Ab", "a%27b", "%281%29", "%21x", "%24y", "%26z", "%3Deq", "%3Ac",
    "%40h", "a%2Bb", "trailing.", "-lead",
    "a*b", "a'b", "(1)", "!x", "$y", "&z", "=eq", ":c", "@h", "a,b;c",
    "%2F", "%2Fnested%2Fkey", "%3ac", "%e3%81%82", "%7Euser", "%41", "%2d",
]
QUERIES = ["", "", "prefix=photos%2F", "list-type=2&prefix=a%2Bb", "marker=%E3%81%82"]
METHODS = ["GET", "PUT", "DELETE"]


def form_s3(path):
    return quote(unquote_to_bytes(path), safe="/-_.~")


def form_as_sent(path):
    return path


def form_keep_escapes(path):
    out, i = [], 0
    while i < len(path):
        if path[i] == "%" and re.fullmatch(r"[0-9A-Fa-f]{2}", path[i + 1:i + 3]):
            out.append(path[i:i + 3])
            i += 3
        else:
            out.append(quote(path[i], safe="/-_.~"))
            i += 1
    return "".join(out)


def form_double(path):
    return path.replace("%", "%25")


FORMS = {
    "s3": form_s3,
    "as-sent": form_as_sent,
    "keep-escapes": form_keep_escapes,
    "double": form_double,
}


def hmac_sha256(key, msg):
    return hmac.new(key, msg.encode(), hashlib.sha256).digest()


def sign(method, canonical_path, query, host, akid, secret, now):
    amz_date = now.strftime("%Y%m%dT%H%M%SZ")
    day = now.strftime("%Y%m%d")
    scope = f"{day}/{REGION}/s3/aws4_request"
    # the queries are in canonical form already, sorted included
    canonical = "\n".join([
        method, canonical_path, query,
        f"host:{host}", f"x-amz-content-sha256:{EMPTY_SHA256}", f"x-amz-date:{amz_date}", "",
        "host;x-amz-content-sha256;x-amz-date", EMPTY_SHA256,
    ])
    to_sign = "\n".join(["AWS4-HMAC-SHA256", amz_date, scope, hashlib.sha256(canonical.encode()).hexdigest()])
    key = ("AWS4" + secret).encode()
    for part in (day, REGION, "s3", "aws4_request"):
        key = hmac_sha256(key, part)
    signature = hmac.new(key, to_sign.encode(), hashlib.sha256).hexdigest()
    return [
        ["Authorization", f"AWS4-HMAC-SHA256 Credential={akid}/{scope}, "
                          f"SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature={signature}"],
        ["X-Amz-Date", amz_date],
        ["X-Amz-Content-Sha256", EMPTY_SHA256],
    ]


def send(tls, port, method, uri, host, headers):
    """Send the request line as given, with no client in between to escape it."""
    head = f"{method} {uri} HTTP/1.1\r\nHost: {host}\r\n"
    for k, v in headers:
        head += f"{k}: {v}\r\n"
    head += "Content-Length: 0\r\nConnection: close\r\n\r\n"
    with socket.create_connection(("127.0.0.1", port), timeout=10) as raw:
        with tls.wrap_socket(raw, server_hostname="127.0.0.1") as conn:
            conn.sendall(head.encode())
            buf = b""
            while chunk := conn.recv(65536):
                buf += chunk
    text = buf.decode("utf-8", "replace")
    status = int(text.split(" ", 2)[1])
    code = re.search(r"<Code>([^<]*)</Code>", text)
    return status, code.group(1) if code else ""


def verdict(status, code, what):
    if status == 403 and code == "SignatureDoesNotMatch":
        return "refused"
    # the signature passed: the object is there, is not, or was removed
    if status in (200, 204) or (status == 404 and code == "NoSuchKey"):
        return "accepted"
    raise RuntimeError(f"the emulator answered {status} {code} to {what}: neither verdict")


def start_emulator(binary, home):
    env = dict(os.environ, HOME=home)
    proc = subprocess.Popen([binary, "-p", "0", "--telemetry", "off"], env=env,
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    root = os.path.join(home, ".aws", "emulator")
    for _ in range(300):
        if proc.poll() is not None:
            raise RuntimeError(f"the emulator exited with {proc.returncode}")
        ports = [d for d in os.listdir(root) if d.isdigit()] if os.path.isdir(root) else []
        if ports and os.path.exists(os.path.join(root, ports[0], "ca.pem")):
            return proc, int(ports[0]), os.path.join(root, ports[0])
        time.sleep(0.1)
    proc.kill()
    raise RuntimeError("the emulator did not start")


def wait_ready(tls, port):
    for _ in range(100):
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=2) as raw:
                with tls.wrap_socket(raw, server_hostname="127.0.0.1"):
                    return
        except OSError:
            time.sleep(0.1)
    raise RuntimeError("the emulator does not answer")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--emulator", required=True, help="the aws-emulator binary")
    ap.add_argument("--seed", type=int, default=20260815)
    ap.add_argument("--count", type=int, default=192)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()

    version = subprocess.run([args.emulator, "-v"], capture_output=True, text=True, check=True).stdout
    version = " ".join(version.split())
    rng = random.Random(args.seed)
    vectors = []
    with tempfile.TemporaryDirectory() as home:
        proc, port, state = start_emulator(args.emulator, home)
        try:
            creds = configparser.ConfigParser()
            creds.read(os.path.join(state, "emulator_credentials"))
            akid = creds["default"]["aws_access_key_id"]
            secret = creds["default"]["aws_secret_access_key"]
            tls = ssl.create_default_context(cafile=os.path.join(state, "ca.pem"))
            wait_ready(tls, port)
            host = f"127.0.0.1:{port}"

            def now():
                return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0)

            status, code = send(tls, port, "PUT", f"/{BUCKET}", host,
                                sign("PUT", f"/{BUCKET}", "", host, akid, secret, now()))
            if status != 200:
                raise RuntimeError(f"creating the bucket: {status} {code}")

            for i in range(args.count):
                method = rng.choice(METHODS)
                # under a key prefix, so that an empty segment never makes
                # the request one on the bucket
                path = f"/{BUCKET}/k/" + "/".join(rng.choice(PATH_TOKENS) for _ in range(rng.randint(1, 3)))
                query = rng.choice(QUERIES) if method == "GET" else ""
                form = rng.choice(list(FORMS))
                uri = path + ("?" + query if query else "")
                t = now()
                headers = sign(method, FORMS[form](path), query, host, akid, secret, t)
                status, code = send(tls, port, method, uri, host, headers)
                v = verdict(status, code, f"{method} {uri} signed {form}")
                vectors.append({
                    "name": f"{i:03d}-{method}-{form}-{v}",
                    "type": "header",
                    "method": method,
                    "host": host,
                    "uri": uri,
                    "headers": headers,
                    "access_key_id": akid,
                    "secret_access_key": secret,
                    "session_token": "",
                    "region": REGION,
                    "timestamp": t.strftime("%Y-%m-%dT%H:%M:%SZ"),
                    "payload_hash": EMPTY_SHA256,
                    "verdict": v,
                })
        finally:
            proc.terminate()
            proc.wait(timeout=10)

    counts = {v: sum(1 for x in vectors if x["verdict"] == v) for v in ("accepted", "refused")}
    if not all(counts.values()):
        raise RuntimeError(f"one verdict only, nothing is told apart: {counts}")
    with open(args.out, "w") as f:
        json.dump({
            "generator": "sigv4/testdata/crosscheck/generate_emulator.py",
            "emulator_version": version,
            "seed": args.seed,
            "vectors": vectors,
        }, f, ensure_ascii=False, indent=1)
        f.write("\n")
    print(f"{len(vectors)} vectors -> {args.out} ({version}; "
          f"{counts['accepted']} accepted, {counts['refused']} refused)")


if __name__ == "__main__":
    main()
