#!/usr/bin/env python3
"""Verify the built Go-HTTPGuard image against a disposable HTTPS backend on Linux."""

import argparse
import base64
import contextlib
import hashlib
import hmac
import http.client
import http.server
import json
from pathlib import Path
from queue import Empty, Queue
import secrets
import socket
import ssl
import subprocess
import tempfile
import threading
import time
import uuid


class Backend(http.server.BaseHTTPRequestHandler):
    """Respond only with fixture data for the synchronous proxy and audit paths."""

    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'proxy TLS fixture')

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get('Content-Length', '0')))
        self.server.audit.put((self.headers.get('Content-Type'), json.loads(raw)))
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'{}')

    def log_message(self, *_args):
        pass


def port():
    """Pick a free loopback port for the short-lived guard process."""
    with socket.socket() as server:
        server.bind(('127.0.0.1', 0))
        return server.getsockname()[1]


def token(secret):
    """Sign a normal, short-lived fixture token without using any real credentials."""
    def encode(data):
        return base64.urlsafe_b64encode(data).rstrip(b'=')

    header = encode(b'{"alg":"HS512","typ":"JWT"}')
    claims = encode(json.dumps({'uid': 'fixture', 'exp': int(time.time()) + 60}).encode())
    body = header + b'.' + claims
    return (body + b'.' + encode(hmac.digest(secret.encode(), body, hashlib.sha512))).decode()


def request(address, cookie):
    """Read one proxy response without relying on shell utilities inside the image."""
    with contextlib.closing(http.client.HTTPConnection('127.0.0.1', address, timeout=3)) as connection:
        connection.request('GET', '/acceptance', headers={'Cookie': 'token=' + cookie} if cookie else {})
        response = connection.getresponse()
        return response.status, response.read()


def check_guard(image, directory, backend, trust):
    """Check that a trusted backend works, and the same untrusted backend is rejected."""
    guard_port = port()
    secret = secrets.token_hex(32)
    (directory / 'settings.yml').write_text(f"""
addr: "127.0.0.1:{guard_port}"
audit: "https://127.0.0.1:{backend.server_port}/audit"
backend: "https://127.0.0.1:{backend.server_port}"
secret: "{secret}"
users:
  - username: "fixture"
    permissions:
      get:
        - "/"
""", encoding='utf-8')
    name = 'httpguard-tls-' + uuid.uuid4().hex[:12]
    command = [
        'docker', 'run', '-d', '--name', name, '--network', 'host',
        '--mount', f'type=bind,source={directory / "settings.yml"},target=/fixture/settings.yml,readonly',
    ]
    if trust:
        command += [
            '--entrypoint', '/bin/sh', '--mount',
            f'type=bind,source={directory / "root.crt"},target=/usr/local/share/ca-certificates/fixture.crt,readonly',
            image, '-ec', 'update-ca-certificates && exec ./go-httpguard --config=/fixture/settings.yml',
        ]
    else:
        command += [image, '--config=/fixture/settings.yml']
    subprocess.run(command, check=True, stdout=subprocess.DEVNULL)
    try:
        for attempt in range(40):
            try:
                status, _ = request(guard_port, None)
                break
            except (OSError, http.client.HTTPException):
                if attempt == 39:
                    raise
                time.sleep(0.1)
        assert status == 403, f'expected 403 from guard with no token, got {status}'
        status, body = request(guard_port, token(secret))
        if trust:
            assert (status, body) == (200, b'proxy TLS fixture'), f'trusted HTTPS backend got {status}'
            mime, audit = backend.audit.get(timeout=3)
            assert mime == 'application/json'
            assert audit['username'] == 'fixture' and audit['path'] == '/acceptance'
            assert audit['method'] == 'GET' and audit['body'] == ''
            assert audit['expires_at'] and audit['@timestamp']
        else:
            assert status == 502, f'untrusted HTTPS backend got {status}'
            try:
                backend.audit.get(timeout=0.2)
            except Empty:
                pass
            else:
                raise AssertionError('untrusted audit backend received a record')
    except Exception:
        subprocess.run(['docker', 'logs', name], check=False)
        raise
    finally:
        subprocess.run(['docker', 'rm', '-f', name], check=False, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('image', help='locally built final image')
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        directory = Path(temp)
        subprocess.run([
            'openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
            '-subj', '/CN=go-httpguard fixture', '-addext', 'subjectAltName=IP:127.0.0.1',
            '-keyout', str(directory / 'root.key'), '-out', str(directory / 'root.crt'),
        ], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        with http.server.ThreadingHTTPServer(('127.0.0.1', 0), Backend) as backend:
            backend.audit = Queue()
            tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            tls.load_cert_chain(directory / 'root.crt', directory / 'root.key')
            backend.socket = tls.wrap_socket(backend.socket, server_side=True)
            worker = threading.Thread(target=backend.serve_forever)
            worker.start()
            try:
                check_guard(args.image, directory, backend, False)
                check_guard(args.image, directory, backend, True)
            finally:
                backend.shutdown()
                worker.join()
    print('TLS image checks passed: rejects unknown CA, then proxies using the installed Alpine trust store.')


if __name__ == '__main__':
    main()
