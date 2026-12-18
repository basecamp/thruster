## v0.1.30 / 2026-12-18

* Tighten which requests and responses the cache stores

## v0.1.29 / 2026-12-14

* Build with Go 1.27.5, update dependencies (#169)

## v0.1.28 / 2026-11-16

* Build with Go 1.27.4, update dependencies (#163)
* Update Go to 1.27.3 (#161)
* Build with Go 1.27.2, update dependencies (#158)

## v0.1.27 / 2026-09-28

* Update dependencies (#154)
* Bump golang.org/x/crypto to v0.56.0 (#152)
* Build with Go 1.27.1, update dependencies, add make check (#150)

## v0.1.26 / 2026-08-24

* Add X-Request-ID header to requests and logs (#148)
* Build with Go 1.27.0 (#147)
* Build with Go 1.26.6 (#145)

## v0.1.25 / 2026-08-11

* Bypass all uncacheable requests (#142)

## v0.1.24 / 2026-08-11

* Use struct types as cache keys

## v0.1.23 / 2026-07-16

* Build with Go 1.26.5 (#140)

## v0.1.22 / 2026-06-29

* Build with Go 1.26.4
* Exclude image types from compression (#137)

## v0.1.21 / 2026-05-17

* Build with Go 1.26.3

## v0.1.20 / 2026-03-25

* Only redirect HTTP->HTTPS for policy-allowed hosts

## v0.1.19 / 2026-03-06

* Build with Go 1.26.1

## v0.1.18 / 2026-02-02

* Return correct exit code when terminated with signal (#110)
* Build with Go 1.25.6

## v0.1.17 / 2025-12-16

* Mitigate BREACH attacks with random jitter and optional compression guard (#102)

## v0.1.16 / 2025-10-19

* Build with Go 1.25 (#93)
* Fail with an error if unable to bind to port (#92)
* Add H2C support behind H2C_ENABLED flag (#89)

## v0.1.15 / 2025-08-05

* Ensure responses are flushable (preventing issues with SSE) (#87)
* Add host to cache key (#86)
* Add X-Request-Start header (#85)
* Add `LOG_REQUESTS` option to control request logging (#50)

## v0.1.14 / 2025-06-18

* Build with Go 1.24.4 (#81)

## v0.1.13 / 2025-04-21

* Update deps to address CVEs (#74)
* Build with Go 1.24.2

## v0.1.12 / 2025-03-10

* Build with Go 1.23.7 (#69)

## v0.1.11 / 2025-02-11

* Build with Go 1.23.6 (#67)
* Allow disabling compression with env var (#56)

## v0.1.10 / 2025-01-06

* Avoid runtime glibc dependency in dist builds

## v0.1.9 / 2024-11-13

* Build with Go 1.23.3

## v0.1.8 / 2024-08-06

* Only forward X-Forwarded-* by default when not using TLS

## v0.1.7 / 2024-07-11

* Preserve existing X-Forwarded-* headers when present

## v0.1.6 / 2024-07-10

* Properly handle an empty TLS_DOMAIN value

## v0.1.5 / 2024-07-09

* Fix bug where replacing existing cache items could lead to a crash during
  eviction
* Accept comma-separated `TLS_DOMAIN` to support multiple domains (#28)
* Populate `X-Forwarded-For`, `X-Forwarded-Host` and `X-Forwarded-Proto`
  headers (#29)

## v0.1.4 / 2024-04-26

* [BREAKING] Rename the `SSL_DOMAIN` env to `TLS_DOMAIN` (#13)
* Set `stdin` in upstream process (#18)

## v0.1.3 / 2024-03-21

* Disable transparent proxy compression (#11)

## v0.1.2 / 2024-03-19

* Don't cache `Range` requests

## v0.1.1 / 2024-03-18

* Ensure `Content-Length` set correctly in `X-Sendfile` responses (#10)

## v0.1.0 / 2024-03-07

* Build with Go 1.22.1
* Use stdlib `MaxBytesHandler` for request size limiting

## v0.0.3 / 2024-03-06

* Support additional ACME providers
* Respond with `413`, not `400` when blocking oversized requests
* Allow prefixing env vars with `THRUSTER_` to avoid naming clashes
* Additional debug-level logging

## v0.0.2 / 2024-02-28

* Support `Vary` header in HTTP caching
* Return `X-Cache` `bypass` when not caching request

## v0.0.1 / 2024-02-14

* Initial version
