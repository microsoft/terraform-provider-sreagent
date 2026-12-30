# Resource Contract Specification: `sreagent_knowledge_file`

`sreagent_knowledge_file` uploads a knowledge file to an Azure SRE Agent
data-plane instance. The agent indexes the file for semantic search. Its
companion data source is `data.sreagent_knowledge_file` (single lookup by
`name`).

A knowledge file is a data-plane connector whose
`properties.dataConnectorType` is `KnowledgeFile`. It shares the connector
namespace with other connector types (for example `Mcp`, `KustoClient`, and
`KnowledgeWebPage`). This resource reads, updates, and deletes only
`KnowledgeFile` connectors.

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path | Status |
|---|---|---|
| List | `GET /api/v2/extendedAgent/connectors` | `200` (all connector types) |
| Read | `GET /api/v2/extendedAgent/connectors/{name}` | `200`, or `404` (`application/problem+json`) |
| Create / Update | `PUT /api/v2/extendedAgent/connectors/{name}` (`type: "KnowledgeItem"`) | `200` with the stored envelope |
| Delete | `DELETE /api/v2/extendedAgent/connectors/{name}` | `204`, or `404` when absent |

The Azure CLI `az sre knowledge` commands manage the same objects through the
ARM child resource `Microsoft.App/agents/connectors`. ARM and the data plane
return the same connector list. The ARM view returns `null` for every
`extendedProperties` value, so the provider uses the data-plane route, which
returns file metadata.

### Request Payload

The provider sends the same `extendedProperties` keys as
`az sre knowledge create --type file`: `fileName`, `displayName`,
`contentType`, and `fileContent` (base64 of the raw file bytes). It also always
sends `description`, with `""` when the attribute is unset. It does not send
`dataSource`. The server sets `dataSource` to the connector name.

```json
{
  "name": "contoso-architecture.md",
  "type": "KnowledgeItem",
  "properties": {
    "dataConnectorType": "KnowledgeFile",
    "extendedProperties": {
      "fileName": "contoso-architecture.md",
      "displayName": "contoso-architecture.md",
      "description": "Service map",
      "contentType": "text/markdown",
      "fileContent": "IyBDb250b3NvIGFyY2hpdGVjdHVyZQo="
    }
  }
}
```

### Response Payload

`GET` and `PUT` never return `fileContent`, `fileName`, or a content hash.

```json
{
  "name": "contoso-architecture.md",
  "type": "KnowledgeItem",
  "tags": null,
  "properties": {
    "dataConnectorType": "KnowledgeFile",
    "dataSource": "contoso-architecture.md",
    "extendedProperties": {
      "displayName": "contoso-architecture.md",
      "contentType": "text/markdown",
      "createdBy": "anonymous",
      "lastModifiedBy": "anonymous",
      "fileSize": 23,
      "createdAt": "2026-12-18T18:17:04.9272275Z",
      "lastModifiedAt": "2026-12-18T18:26:36.8309881Z",
      "metadata.filename": "contoso-architecture.md",
      "metadata.uploadedFilename": "contoso-architecture.md"
    },
    "identity": "",
    "keyVaultUri": null,
    "endpoint": null,
    "source": "Agent"
  }
}
```

## Resource Schema (`sreagent_knowledge_file`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Matched case-insensitively. |
| `file_name` | `string` | Optional, Computed | Defaults to `name`. An extension change requires replacement. | Non-blank, no `/` or `\` | Sent as `fileName` and `displayName`. Read from `displayName`, then `metadata.filename`. |
| `description` | `string` | Optional | None | Non-blank | From `description`; `""` reads as null. |
| `content` | `string` | Optional | None | Exactly one of `content` or `content_base64` | UTF-8 text. Stored in state. |
| `content_base64` | `string` | Optional | None | Standard base64 | Binary content. Stored in state. |
| `content_type` | `string` | Optional, Computed | Derived from the `file_name` extension, else `application/octet-stream` | Non-blank | Sent as `contentType`. |
| `content_sha256` | `string` | Computed | Computed from configured content at plan time | None | Not returned by the server. |
| `file_size` | `int64` | Computed | Unknown on update | None | From `fileSize`. |
| `created_at` | `string` | Computed | `UseStateForUnknown()` | None | From `createdAt`. |
| `last_modified_at` | `string` | Computed | Unknown on update | None | From `lastModifiedAt`. |

The default `content_type` table matches the file types that Knowledge settings
indexes (`.md`, `.txt`, `.pdf`, `.docx`, `.pptx`, `.xlsx`, `.doc`, `.ppt`,
`.xls`, `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp`, `.bmp`, `.tiff`, `.tif`,
`.json`, `.csv`, `.log`, `.yaml`, `.yml`, `.xml`, `.ini`, `.conf`, `.cfg`,
`.config`, `.properties`) and the content types `az sre` sends for each.

## Data Source Schema

- **`data.sreagent_knowledge_file`:** `name` (Required), plus Computed
  `file_name`, `description`, `content_type`, `file_size`, `created_at`, and
  `last_modified_at`. The data source omits `content`, `content_base64`, and
  `content_sha256` because the server never returns file content.

## Provider Behavior (Unit-Tested)

- When `Create` returns an error but the server saved the file, the error tells
  the user to import the file before the next apply.
- Inherits all shared behaviors in [README.md](README.md). `Update` preserves
  unmodeled top-level properties (such as `dataSource`, `identity`, and
  `source`) and always re-uploads the full file.
- `Read`, the data source, and import fail with "Connector Is Not a Knowledge
  File" when the connector exists with another `dataConnectorType`.
- `Update` and `Delete` check the existing `dataConnectorType` first and send
  no `PUT` or `DELETE` to a non-`KnowledgeFile` connector.
- `Create` fails with an import hint when any connector already uses the name.
- `Read` keeps `content`, `content_base64`, and `content_sha256` from state.
  When the server `lastModifiedAt` differs from state, `Read` clears
  `content_sha256` so the next plan re-uploads the configured content. An
  out-of-band edit is detected only through `lastModifiedAt`.
- After `terraform import`, state has no content, so the first apply
  re-uploads the configured content.
- `ValidateConfig` warns when the file extension is not in the indexed list.
- The search index uses the extension from the original upload. Terraform replaces
  the connector when the effective file extension changes, ignoring case.
  Other `file_name` changes update the existing connector.
- If another owner takes over after planning, the provider stops before `DELETE`.
  Refresh the plan to see the ownership change.

## Observed Server Behavior (Verified 2026-12-18, updated 2026-12-29)

- `PUT` creates or fully replaces the file and returns HTTP `200`. Replacing
  keeps `createdAt` and updates `displayName`, `contentType`, `fileSize`,
  `metadata.filename`, and `lastModifiedAt`. `lastModifiedAt` stayed stable
  across later `GET` calls.
- On 2026-12-29, changing `.md` to `.txt` updated the displayed name and both
  filename metadata fields. The response did not expose the indexed storage path.
- A `PUT` without `fileContent` on an existing file updates only `displayName`
  and keeps the stored content, `contentType`, and `metadata.filename`. The
  provider always sends `fileContent`, including `""` for empty content, which
  replaces the stored bytes (`fileSize` `0`).
- `description` round-trips (verified 2026-12-23). A `PUT` that omits it keeps
  the stored value, and `""` clears it. An explicit `null` stores the text
  `null`, so the provider never sends `null`.
- Without `contentType`, the server stores `application/octet-stream`. Without
  `fileName`, `metadata.filename` becomes `{name}.bin`.
- `fileSize` equals the decoded byte count. Empty content is accepted
  (`fileSize` `0`). A 16 MiB + 1 byte upload was accepted, although the
  documented limit is 16 MB per file.
- Invalid base64 in `fileContent` returns HTTP `400` with
  `{"error":"Invalid base64 in 'fileContent'. ..."}`.
- The server accepts files with extensions it does not index, but the agent
  does not find their content.
- Names are case-insensitive (`GET` with different casing returns the stored
  name). The data plane accepts dots in names. `az sre knowledge create`
  restricts new names to 2 to 32 letters, digits, and hyphens, and its other
  commands read names with dots.
- An unknown route under `/api/v2/extendedAgent/` returns HTTP `200` with a
  `text/html` SPA page, which the shared HTML guard classifies as
  `ErrRouteUnavailable`.
