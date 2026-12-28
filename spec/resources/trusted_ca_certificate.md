# Resource Contract Specification: `sreagent_trusted_ca_certificate`

`sreagent_trusted_ca_certificate` manages the certificate authority (CA)
certificates that an Azure SRE Agent trusts for one host pattern when its
workspace connects to other services. Its companion data source is
`data.sreagent_trusted_ca_certificate` (single lookup by `host_pattern`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| Read | `GET /api/v2/extendedAgent/workspace/trustedCaCertificates` (list only) |
| Create / Update | `PUT /api/v2/extendedAgent/workspace/trustedCaCertificates` |
| Delete | `DELETE /api/v2/extendedAgent/workspace/trustedCaCertificates?hostPattern={pattern}` |

### JSON Payload Shape

The route doesn't use the `{name, type, properties}` envelope. The request
holds PEM text:

```json
{
  "hostPattern": "*.internal.contoso.com",
  "certificates": ["-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----\n"]
}
```

The response holds parsed certificates. `GET` returns the same objects in a
`value` array:

```json
{
  "hostPattern": "*.internal.contoso.com",
  "certificates": [
    {
      "thumbprint": "<sha256-hex>",
      "subject": "CN=Contoso Root CA",
      "notAfter": "2035-01-01T00:00:00+00:00",
      "pem": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----"
    }
  ]
}
```

## Resource Schema (`sreagent_trusted_ca_certificate`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `host_pattern` | `string` | Required | `RequiresReplace()` | Lowercase host name, leading `*.` wildcard, or `*` | Lookup key and import ID. |
| `certificates` | `set(string)` | Required | None | At least one value; only `CERTIFICATE` PEM blocks | A value can hold several certificates. |
| `certificate_details` | `list(object)` | Computed | None | None | `thumbprint`, `subject`, and `not_after` of each certificate. |

## Data Source Schema

- **`data.sreagent_trusted_ca_certificate`:** `host_pattern` (Required), plus
  Computed `certificates` and `certificate_details`.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md).
- Only a successful list without the host pattern establishes absence. An HTTP
  `404` on the collection blocks creation and keeps existing state.
- `Update` and `Delete` check the latest ownership markers before writing.
- Compares certificates by SHA-256 thumbprint. Line endings, comments, order,
  and the grouping of certificates into values don't cause a diff.
- When the certificates differ, writes each server certificate to state as its
  own value that ends in a newline.
- Accepts X.509 certificate blocks, blank lines, and `#` comments. Rejects
  malformed blocks and other text without repeating the input in diagnostics.
- Leaves expiry and CA policy checks to the server.
- After an import, the first plan can show an update when the configured PEM
  text differs from the server text. Applying it changes nothing on the agent.

## Observed Server Behavior (Verified 2026-12-23)

- `PUT` returns HTTP `200`, keeps the order of certificates, and stores a
  duplicate once. It replaces every certificate for the host pattern.
- `PUT` trims `hostPattern`, changes it to lowercase, and drops one trailing
  dot. The provider requires that form so that the value round-trips.
- `PUT` accepts underscores and single-label names such as `localhost`. It
  returns HTTP `400` for IP addresses, ports, and wildcards in other positions.
- `PUT` returns HTTP `400` for an empty list and for a certificate that isn't a
  CA certificate.
- `DELETE` returns HTTP `204`, and HTTP `404` when the entry is absent.
