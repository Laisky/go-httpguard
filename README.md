# Go-HTTPGuard

## Qualify the container HTTPS path

On a Linux Docker host with Python 3 and OpenSSL available:

```sh
docker build --pull -t go-httpguard:local .
python3 scripts/check-image-tls.py go-httpguard:local
```

This uses disposable containers and loopback-only HTTPS with a temporary
certificate and fixture credentials. It checks that an unknown CA is rejected,
then installs the fixture CA using Alpine's normal certificate management and
verifies the authenticated proxy response and the audit JSON sent over HTTPS.
The runtime image installs Alpine's CA bundle itself rather than copying it
from the builder. To exercise the same synthetic HTTPS behavior without Docker:

```sh
go build -o /tmp/go-httpguard ./entrypoints
python3 scripts/check-image-tls.py --binary /tmp/go-httpguard
```

This legacy branch uses fasthttp, not Gin. Use Go 1.27 or newer to build it;
the repository pins the stable Go 1.27 toolchain used for validation.

Prepare:

```sh
git clone git@gitlab.com:Laisky/configs.git /opt/config
```

Run:

```sh
go run entrypoints/main.go --config=/etc/go-httpguard/settings --debug --dry
```

Settings.yml:

```
addr: "0.0.0.0:24215"
audit: "http://xxx/httpguard/logs"
backend: "http://xxx"
secret: "<configure-your-own-high-entropy-secret>"
users:
  - username: "readonly"
    password: "readonly"
    permissions:
      get:
        - "/"
      head:
        - "/"
  - username: "laisky"
    permissions:
      get:
        - "/"
      head:
        - "/"
      post:
        - "/"
```

token:

```js
{
  "exp": 4701978061,
  "uid": "jiudian-ai"
}
```

Each request should has the Cookie named `token`:

![demo](https://s3.laisky.com/uploads/2018/06/jwt-demo.jpg)

Sign tokens with HS512 and your configured secret. The `uid` must be listed
in `users`, and the `exp` value is a Unix timestamp. If you use older signed
tokens with `username` and RFC 3339 `expires_at`, both their signature and
expiry are verified before forwarding.

![generate](https://s3.laisky.com/uploads/2019/12/go-httpguard.png)

