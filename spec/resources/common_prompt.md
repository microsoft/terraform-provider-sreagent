# Resource Contract Specification: `sreagent_common_prompt`

`sreagent_common_prompt` manages a named, reusable prompt snippet
(`CommonPrompt`) on an Azure SRE Agent data-plane instance. Companion data
sources are `data.sreagent_common_prompt` (single lookup by `name`) and
`data.sreagent_common_prompts` (sorted list of all common prompts).

Important distinction: `sreagent_common_prompt` manages named prompt fragments
that subagents can reference by name through `commonPrompts` (exposed in the
Azure CLI under `az sre instructions`). It does not configure the portal's
agent-wide Custom instructions box; use
`sreagent_agent_settings.custom_instructions` for agent-wide custom
instructions.

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/commonprompts` |
| Read | `GET /api/v2/extendedAgent/commonprompts/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/commonprompts/{name}` (`type: "CommonPrompt"`) |
| Delete | `DELETE /api/v2/extendedAgent/commonprompts/{name}` |

### JSON Payload Shape

```json
{
  "name": "citation-guidelines",
  "type": "CommonPrompt",
  "properties": {
    "prompt": "Always cite the runbook section, Azure resource ID, and metric time range in every finding."
  }
}
```

## Resource Schema (`sreagent_common_prompt`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `prompt` | `string` | Required | None | Non-blank | Reusable prompt text (`properties.prompt`). Use `file("${path.module}/...")` to load longer fragments from disk. |

## Data Source Schemas

- **`data.sreagent_common_prompt`:** `name` (Required), plus Computed `prompt`.
- **`data.sreagent_common_prompts`:** Computed `common_prompts` list sorted
  by `name` using the same item attributes (`name` and `prompt`).

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, unmodeled-key preservation, and external-ownership
  handling.
- Preserves prior `name` casing in Terraform state whenever `env.Name` matches
  the configured name case-insensitively.
- Rejects blank `prompt` strings during plan validation even though the live
  data plane accepts an empty `""` string on `PUT`.

## Observed Server Behavior (Verified 2026-12-14)

- `GET /api/v2/extendedAgent/commonprompts` returns HTTP `200` with
  `{"value": [...], "nextLink": null}`.
- `GET /api/v2/extendedAgent/commonprompts/{name}` matches `name`
  case-insensitively (for example, `GET .../TFPROBE-PROMPT-1` returns HTTP
  `200` with the stored original casing), and returns HTTP `404`
  (`application/problem+json`) when absent.
- `PUT /api/v2/extendedAgent/commonprompts/{name}` returns HTTP `202 Accepted`
  for both create and update and echoes the full `CommonPrompt` envelope
  synchronously (`{"name": "...", "type": "CommonPrompt", "tags": null, "properties": {"prompt": "..."}}`).
- `properties.prompt` is the only persisted property. Extra fields sent inside
  `properties` (such as `description` or `content`) are silently dropped by
  the server rather than rejected or echoed.
- `DELETE /api/v2/extendedAgent/commonprompts/{name}` returns HTTP `202
  Accepted` with an empty body when present and unreferenced, and HTTP `404`
  (`application/problem+json`) when already absent.
- Subagent `commonPrompts` reference behavior:
  - `PUT /api/v2/extendedAgent/agents/{name}` accepts `properties.commonPrompts`
    as an array of existing common prompt names, echoes it on `GET`, and clears
    it when `[]` is sent.
  - Referencing a nonexistent common prompt name on a subagent returns HTTP
    `400` (`ValidationFailure`: `Common prompt '<name>' does not exist.`).
  - Issuing `DELETE /api/v2/extendedAgent/commonprompts/{name}` while a
    subagent still references that prompt returns HTTP `405 Method Not Allowed`
    with an empty body, while removing the prompt record on the server. Remove
    subagent references before deleting a common prompt.

