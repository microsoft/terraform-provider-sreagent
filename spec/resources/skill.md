# Resource Contract Specification: `sreagent_skill`

`sreagent_skill` manages a custom skill on an Azure SRE Agent data-plane
instance. Companion data sources are `data.sreagent_skill` (single lookup by
`name`) and `data.sreagent_skills` (sorted list of all skills).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/skills` |
| Read | `GET /api/v2/extendedAgent/skills/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/skills/{name}` (`type: "Skill"`) |
| Delete | `DELETE /api/v2/extendedAgent/skills/{name}` |

### JSON Payload Shape

```json
{
  "name": "incident-triage",
  "type": "Skill",
  "properties": {
    "description": "Guides initial triage for Azure resource health alerts.",
    "tools": ["RunAzCliReadCommands"],
    "skillContent": "# Incident Triage\n\nFollow these steps...",
    "additionalFiles": [
      {
        "filePath": "references/checklist.md",
        "content": "- Verify regional health\n- Check recent rollouts"
      }
    ]
  }
}
```

## Resource Schema (`sreagent_skill`)

| Attribute | Type | Requirement | Modifiers | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `description` | `string` | Required | None | Non-blank | Explains when the agent should use the skill. |
| `skill_content` | `string` | Required | None | Non-blank | Primary Markdown instruction body (`SKILL.md`). |
| `tools` | `set(string)` | Optional | None | Non-blank elements | Unordered tool names enabled for the skill. |
| `additional_files` | `set(object)` | Optional | None | Unique `file_path` | Inline UTF-8 files bundled with the skill. |
| `additional_files[].file_path` | `string` | Required | None | Relative POSIX path | No leading/trailing `/`, `\`, `.`, or `..`. |
| `additional_files[].content` | `string` | Required | None | None | Inline UTF-8 content; load disk files with `file("${path.module}/...")`. |

## Data Source Schemas

- **`data.sreagent_skill`:** `name` (Required), plus Computed `description`,
  `skill_content`, `tools`, and `additional_files`.
- **`data.sreagent_skills`:** Computed `skills` list sorted by `name` using the
  same item attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- Preserves prior `name` casing in Terraform state whenever `env.Name` matches
  the configured name case-insensitively.
- Empty `tools` and `additional_files` preserve `null` when prior state was
  `null`, while surfacing non-empty remote additions as drift.
- Rejects duplicate `additional_files[].file_path` entries during
  `ValidateConfig` before any API call runs.

## Observed Server Behavior (Verified 2026-12-14)

- Skill names are matched case-insensitively on `/api/v2/extendedAgent/skills/{name}`.
- `PUT` returns the stored `Skill` envelope directly without requiring a
  follow-up `GET`.
- External ownership markers returned on `properties`: `sourcePluginInstallation`,
  `workspacePath`, and `sourceCodeRepo`.
- `additional_files` stores inline UTF-8 content; external blob or checksum-only
  tracking is deferred beyond v0.1.
