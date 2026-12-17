# Proposal

## Why

47232 was the port of a retired Python helper. With it gone, `cockpit web` takes 47232, next to the
feed on 47231, so one port serves the page and the session commands.

## What Changes

- The default of `cockpit web` is `127.0.0.1:47232` instead of `127.0.0.1:47233`.
- **BREAKING**: anyone who opens or embeds the page at 47233 without `--listen` must use 47232 (or
  pass `--listen 127.0.0.1:47233`).

## Capabilities

### Modified Capabilities

- `web-page`: the default address of the page.

## Impact

`internal/web/web.go`, the README, the `cu` plugin commands.
