## Dummy OIDC Identity Provider

**Last Updated:** December 16, 2026

A minimal OpenID Connect provider for local development and tests, built on `zitadel/oidc/v3`. It accepts any client ID and secret and authenticates without user interaction. The `dummy-oidc` service in `compose.yaml` runs the published image, which `make docker-dummy-oidc` builds from this directory.

### Issuer

- Requests that reach the service directly (`http://dummy-oidc:9998`) use the issuer `http://dummy-oidc:9998`.
- Requests that Traefik forwards from `https://dummy-oidc.localssl.dev` carry `X-Forwarded-Proto: https`, so the provider answers with the issuer `https://dummy-oidc.localssl.dev` and matching endpoints. Use this address where the client requires an `https` issuer, as PhotoPrism does for `PHOTOPRISM_OIDC_URI`.

### Test Identities

An authorization request selects a test user with its `login_hint` parameter. Without one, the default identity is used; an unknown hint is refused with `invalid_request`.

| `login_hint` | Subject       | Username                   | Email                      | Verified | Other Claims                                                                                |
|--------------|---------------|----------------------------|----------------------------|----------|---------------------------------------------------------------------------------------------|
| *(none)*     | `sub00000001` | `prefname`                 | `test@example.com`         | yes      | -                                                                                           |
| `olivia`     | `sub00000002` | `olivia`                   | `olivia@example.com`       | yes      | `groups`: `photoprism-admin`, `staff`                                                       |
| `oscar`      | `sub00000003` | `oscar`                    | `oscar@example.com`        | yes      | `groups`: `photoprism-user`                                                                 |
| `otto`       | `sub00000004` | `otto`                     | `otto@example.com`         | no       | -                                                                                           |
| `ola`        | `sub00000005` | `ola`                      | `ola@example.org`          | yes      | -                                                                                           |
| `odette`     | `sub00000006` | `odette`                   | `odette@example.com`       | yes      | group overage (`_claim_names`/`_claim_sources`)                                             |
| `petra`      | `sub00000007` | `petra`                    | `petra@example.com`        | yes      | `pp_issuer_kind`: `portal`, `pp_role`: `manager`                                            |
| `alice`      | `sub00000008` | `alice`                    | `alice.oidc@example.com`   | yes      | name of a local account in the test fixtures                                                |
| `nobody`     | `sub00000009` | -                          | `nobody@example.com`       | no       | no claim to derive a username from                                                          |
| `jose`       | `sub00000010` | `josé`                     | `jose@example.com`         | yes      | non-ASCII name claims (`name`: `José García`)                                               |
| `josefa`     | `sub00000011` | `josefa.núñez`             | `josefa@example.com`       | no       | non-ASCII username, ASCII `name` (`Josefa Nunez`)                                           |
| `jesus`      | `sub00000012` | `jesús`                    | `jesus@example.com`        | no       | only non-ASCII name claims                                                                  |
| `kate`       | `sub00000013` | `kate`                     | `\u212Aate@example.com`    | yes      | verified email address with a non-ASCII character                                           |
| `zora`       | `sub00000014` | `zora`                     | `zora@example.com`         | yes      | `zoneinfo`: `Europe/Berlin`                                                                 |
| `zeno`       | `sub00000015` | `zeno`                     | `zeno@example.com`         | yes      | `zoneinfo` that is not a valid time zone name                                               |
| `soren`      | `sub00000016` | `soren.moller@example.com` | `soren.moller@example.com` | no       | Entra-shaped: non-ASCII `name` (`Søren Møller`), username in the ID token only              |
| `sigrid`     | `sub00000017` | `sigrid.ødegård`           | `sigrid@example.com`       | no       | non-ASCII name claims, username in the ID token only                                        |
| `ingrid`     | `sub00000018` | `cs5gfen1bgxz7s9i`         | `ingrid@example.com`       | no       | reserved username in the ID token only, non-ASCII `name`                                    |
| `erik`       | `sub00000019` | `erik`                     | `erik@example.com`         | yes      | `email_verified` in the ID token only                                                       |
| `nils`       | `sub00000020` | -                          | `nils@example.com`         | yes      | no name claims, `email_verified` in the ID token only                                       |
| `tove`       | `sub00000021` | `tove`                     | `tove@example.com`         | yes      | `name` (`Tove Berg`) and `nickname` in the ID token only                                    |
| `ulla`       | `sub00000022` | `ulla`                     | `ulla@example.com`         | yes      | ID token has another `name` and `nickname` than userinfo                                    |
| `vera`       | `sub00000023` | `vera`                     | `vera@example.com`         | yes      | `email_verified` in the ID token only, which has another address (`vera.other@example.com`) |
| `wanda`      | `sub00000024` | `wanda`                    | `wanda@example.com`        | no       | ID token states `email_verified` as the string `"true"`                                     |
| `paula`      | `sub00000025` | `paula`                    | `paula@example.com`        | yes      | `pp_issuer_kind`: `portal`, `pp_role`: `default`, `groups`: `photoprism-admin`              |

The claims are included in the ID token and returned by the userinfo endpoint, except the claims an identity lists in `UserInfoOmits`, which only the ID token carries, as with Microsoft Entra ID; `IDTokenClaims` replaces or adds claims in the ID token only. Identities are defined in `app/mock/identities.go`.

### Tests

```bash
cd docker/dummy/oidc/app && go test ./...
```
