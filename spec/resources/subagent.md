# Resource Contract Specification: `sreagent_subagent`

`sreagent_subagent` manages a custom subagent on an Azure SRE Agent data-plane
instance. Companion data sources are `data.sreagent_subagent` (single lookup by
`name`) and `data.sreagent_subagents` (sorted list of all subagents).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

The data plane serves subagents under `/api/v2/extendedAgent/agents`; requests
to `/api/v2/extendedAgent/subagents` return an HTML fallback page.

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/agents` |
| Read | `GET /api/v2/extendedAgent/agents/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/agents/{name}` (`type: "ExtendedAgent"`) |
| Delete | `DELETE /api/v2/extendedAgent/agents/{name}` |

### JSON Payload Shape

```json
{
  "name": "incident-investigator",
  "type": "ExtendedAgent",
  "properties": {
    "instructions": "You are an Azure incident investigation specialist. Use read-only tools to inspect resource health, recent deployments, and metrics, then return evidence-backed findings.",
    "handoffDescription": "Use for read-only Azure infrastructure and resource health investigation.",
    "tools": ["RunAzCliReadCommands", "ReadFile"],
    "mcpTools": [],
    "commonTools": [],
    "commonPrompts": ["citation-rules"],
    "connectors": ["kusto-prod"],
    "allowedSkills": ["incident-triage"],
    "allowParallelToolCalls": true,
    "allowAsSubagent": true,
    "allowAsTopLevelAgent": true,
    "enableSkills": true,
    "llmModelName": null,
    "temperature": null,
    "hooks": {
      "PreToolUse": [
        {
          "type": "command",
          "matcher": "RunAzCli.*",
          "failMode": "block",
          "timeout": 30,
          "script": "#!/bin/bash\nexit 0"
        }
      ],
      "Stop": [
        {
          "type": "prompt",
          "prompt": "Verify that every finding cites a tool output or resource ID.",
          "failMode": "Allow",
          "timeout": 30,
          "maxRejections": 2
        }
      ]
    }
  }
}
```

## Resource Schema (`sreagent_subagent`)

| Attribute | Type | Requirement | Modifiers | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `instructions` | `string` | Required | None | Non-blank; `>= 50` chars | System instructions defining role and workflow. |
| `handoff_description` | `string` | Required | None | Non-blank | Explains to the main agent when to delegate to this subagent. |
| `tools` | `set(string)` | Optional | None | Non-blank elements | Built-in or custom tool names. |
| `mcp_tools` | `set(string)` | Optional | None | Non-blank elements | MCP tool names. |
| `common_tools` | `set(string)` | Optional | None | Non-blank elements | Common tool names. |
| `common_prompts` | `set(string)` | Optional | None | Non-blank elements | Common prompt names (`sreagent_common_prompt.name`). Server validates existence on `PUT`. |
| `connectors` | `set(string)` | Optional | None | Non-blank elements | Connector names enabled for this subagent. |
| `allowed_skills` | `set(string)` | Optional | None | Non-blank elements | Skill names (`sreagent_skill.name`). |
| `allow_parallel_tool_calls` | `bool` | Optional, Computed | `UseStateForUnknown()` | None | Server-defaulted boolean. |
| `allow_as_subagent` | `bool` | Optional, Computed | `UseStateForUnknown()` | None | Server-defaulted boolean. |
| `allow_as_top_level_agent` | `bool` | Optional, Computed | `UseStateForUnknown()` | None | Server-defaulted boolean. |
| `enable_skills` | `bool` | Optional, Computed | `UseStateForUnknown()` | None | Server-defaulted boolean. |
| `llm_model_name` | `string` | Optional | None | Non-blank | Optional LLM model override. |
| `temperature` | `number` | Optional | None | Between `0` and `2` | Optional sampling temperature override. |
| `hooks` | `object` | Optional | None | Event and entry rules in `ValidateConfig` | Per-subagent lifecycle hooks (`start`, `pre_tool_use`, `post_tool_use`, `stop`). Omit to clear. |

### Intentionally Omitted Workspace-Mode Fields

The following legacy wire properties are intentionally omitted from the
`sreagent_subagent` resource and data-source schemas because they are
unsupported in workspace mode (workspace-mode instances reject newly added
`handoffs` and `agentsAsTools` entries, and reflection/critic settings are
not supported in workspace mode):

- `handoffs`
- `agentsAsTools`
- `maxReflectionCount`
- `criticPromptPath`
- `criticOnHandOff`
- `customReflectionNote`

Because these keys are unmodeled in `SubagentProperties`, `UpdateSubagent`
read-modify-write automatically preserves any grandfathered values on existing
subagents without wiping them.

### Nested `hooks` Schema

Each lifecycle event attribute (`start`, `pre_tool_use`, `post_tool_use`,
`stop`) is an Optional `list(object)` so hook execution order is preserved.

| Hook Entry Attribute | Type | Requirement | Default | Validation | Notes |
|---|---|---|---|---|---|
| `type` | `string` | Required | None | `prompt`, `command` | Hook execution mode. |
| `prompt` | `string` | Optional | None | Non-blank | Required for `prompt` hooks; disallowed for `command`. |
| `command` | `string` | Optional | None | Non-blank | Shell command for `command` hooks; mutually exclusive with `script`. |
| `script` | `string` | Optional | None | Non-blank; shebang `#!/bin/bash` or `#!/usr/bin/env python3` | Inline script for `command` hooks; mutually exclusive with `command`. |
| `matcher` | `string` | Optional | None | Non-blank | Tool-name regex or `*`. Required for `post_tool_use` hooks. |
| `fail_mode` | `string` | Optional | None | Case-insensitive `Allow`, `Block` | Behavior when the hook itself errors or times out. |
| `timeout` | `int64` | Optional, Computed | `30` | `>= 1` | Execution timeout in seconds (static constant default). |
| `max_rejections` | `int64` | Optional | None | `1..25` | Allowed only in `stop` hooks. |
| `model` | `string` | Optional | None | Non-blank | Optional LLM model override. |
| `sources` | `set(string)` | Optional | None | Non-blank elements | Trigger sources; allowed only in `start` hooks. |

## Data Source Schemas

- **`data.sreagent_subagent`:** `name` (Required), plus Computed attributes
  covering every resource attribute above, including `hooks`.
- **`data.sreagent_subagents`:** Computed `subagents` list sorted by `name`
  using the same item attributes, including `hooks`.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors in [README.md](README.md), including
  preserving unmodeled server properties (such as grandfathered `handoffs` and
  `agentsAsTools`, `instructionsOverride`, and `permissions`) on `Update`.
- Ownership guard also checks `isBuiltIn = true` and `isSystem = true` in
  addition to `OwnershipFields`.
- Preserves prior `name` casing in state when `env.Name` matches
  case-insensitively.
- `allow_parallel_tool_calls`, `allow_as_subagent`,
  `allow_as_top_level_agent`, and `enable_skills` use `UseStateForUnknown()`
  because they adopt server-computed defaults.
- Omitting `common_prompts` or `connectors` sends `[]` on `PUT` so previously
  configured entries clear cleanly in place, while keeping state `null` when
  omitted in configuration.
- `ValidateConfig` validates `hooks` entries at plan time: prompt/command/script
  exclusivity, script shebang (`#!/bin/bash` or `#!/usr/bin/env python3`),
  required `matcher` on `post_tool_use`, `stop`-only `max_rejections`, and
  `start`-only `sources`.
- Omitting `hooks` sends `"hooks": null` on `PUT` so previously configured
  subagent hooks clear cleanly in place.

## Observed Server Behavior (Verified 2026-12-15)

- The server enforces a minimum length of 50 characters on `instructions` and
  requires non-blank `handoffDescription` on create and update.
- Legacy subagents created before `handoffDescription` became required may
  return `""` on `GET`; data sources expose the raw value, while managing the
  subagent with `sreagent_subagent` requires setting a non-blank value.
- When omitted on create, `commonPrompts` and `connectors` return `null` on
  `PUT` and `GET`; sending `[]` clears previously set values cleanly in place.
- `commonPrompts` validates target existence synchronously on `PUT` and returns
  HTTP `400` (`Common prompt '<name>' does not exist.`) when a referenced
  prompt is missing. Reference `sreagent_common_prompt.<label>.name` in HCL so
  Terraform creates prompts before subagents and destroys subagents before
  prompts.
- `connectors` does not validate connector target existence synchronously on
  `PUT`.
- Workspace-mode instances reject newly added or modified `handoffs` and
  `agentsAsTools` entries while grandfathering persisted values, and do not
  support reflection/critic fields (`maxReflectionCount`, `criticPromptPath`,
  `criticOnHandOff`, `customReflectionNote`). Because those properties are
  intentionally unmodeled, existing grandfathered values survive Terraform
  `Update` via read-modify-write preservation.
- `properties.hooks` accepts PascalCase event keys (`Start`, `PreToolUse`,
  `PostToolUse`, `Stop`), each containing an ordered array of hook definitions
  using the same wire fields as `sreagent_hook`.
- When `timeout` is omitted on a subagent hook entry, the server defaults it to
  `30`. Configured `failMode` casing (for example `block` or `Allow`) is echoed
  verbatim on `PUT` and `GET`.
- The server returns HTTP `400` when `PostToolUse` omits `matcher`, when
  `script` does not start with `#!/bin/bash` or `#!/usr/bin/env python3`, when
  both `command` and `script` are set, when `timeout` is less than `1`, when
  `maxRejections` is set outside `Stop`, or when `sources` is set outside
  `Start`.
- Sending `"hooks": null`, `"hooks": {}`, or omitting `"hooks"` on `PUT` clears
  all previously configured hooks and returns `"hooks": null`.
- If an external caller writes non-canonical event-key casing (for example
  `preToolUse`), the server echoes that casing on `GET`. The provider decodes
  event keys case-insensitively on read and writes canonical PascalCase on
  `PUT`.
- Remaining unmodeled server properties (`permissions`, prompt overrides such
  as `instructionsOverride`, `disableDocumentRetrieval`, `enableVanillaMode`,
  `addSystemSkills`, and `outputType`) survive Terraform `Update` untouched via
  unmodeled-key preservation.
