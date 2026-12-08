# caddy-request-mirror

Caddy `http.handlers.request_mirror`: copies a request to another upstream while
the original keeps flowing to the next handler.

```json
{
  "handler": "request_mirror",
  "upstream": "10.43.0.20:8080",
  "max_body_size": 1048576,
  "timeout": "5s",
  "header_up": {"X-Mirrored": ["true"]}
}
```

The mirror is best effort: it runs in the background, its response is discarded
and its failure never reaches the client. The request body is buffered up to
`max_body_size` so it can be replayed twice; a larger body is mirrored truncated
while the original request still reaches the next handler untouched.

Build it into Caddy with:

```sh
xcaddy build v2.11.9 --with github.com/brdelphus/caddy-request-mirror@v0.1.0
```
