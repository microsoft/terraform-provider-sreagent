# Resource Contract Specification: `sreagent_hook`

`sreagent_hook` manages a global lifecycle hook on an Azure SRE Agent
data-plane instance. Companion data sources are `data.sreagent_hook` (single
lookup by `name`) and `data.sreagent_hooks` (sorted list of all global hooks).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/hooks` |
| Read | `GET /api/v2/extendedAgent/hooks/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/hooks/{name}` (`type: "GlobalHook"`) |
| Delete | `DELETE /api/v2/extendedAgent/hooks/{name}` |

### JSON Payload Shape

```json
{
  "name": "post-tool-check",
  "type": "GlobalHook",
  "properties": {
    "eventType": "PostToolUse",
    "activationMode": "always",
    "description": "Flag destructive shell commands after execution.",
    "hook": {
      "type": "prompt",
      "prompt": "Warn if the last tool call looks destructive.",
      "matcher": "Bash.*",
      "failMode": "Allow",
      "timeout": 30
    }
  }
}
```

## Resource Schema (`sreagent_hook`)

The provider flattens `properties.hook` into top-level attributes to avoid
nested-object stutter while preserving wire fidelity.

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `event_type` | `string` | Required | None | `Start`, `PreToolUse`, `PostToolUse`, `Stop` | Lifecycle event. |
| `activation_mode` | `string` | Optional, Computed | Default `"always"` | `always`, `onDemand` | Static constant default. |
| `description` | `string` | Optional | None | Non-blank | Human-readable summary. |
| `type` | `string` | Required | None | `prompt`, `command` | Hook execution mode. |
| `prompt` | `string` | Optional | None | Non-blank | Required for `prompt` hooks; disallowed for `command`. |
| `command` | `string` | Optional | None | Non-blank | Shell command for `command` hooks; mutually exclusive with `script`. |
| `script` | `string` | Optional | None | Non-blank; shebang `#!/bin/bash` or `#!/usr/bin/env python3` | Inline script for `command` hooks; mutually exclusive with `command`. |
| `matcher` | `string` | Optional | None | Non-blank | Tool-name regex or `*`. Required when `event_type = "PostToolUse"`. |
| `fail_mode` | `string` | Optional | None | Case-insensitive `Allow`, `Block` | Behavior if the hook errors or times out. |
| `timeout` | `int64` | Optional, Computed | Default `30` | `>= 1` | Execution timeout in seconds (static constant default). |
| `max_rejections` | `int64` | Optional | None | `1..25` | Allowed only when `event_type = "Stop"`. |
| `model` | `string` | Optional | None | Non-blank | Optional LLM model override. |
| `sources` | `set(string)` | Optional | None | Non-blank elements | Trigger sources; allowed only when `event_type = "Start"`. |

## Data Source Schemas

- **`data.sreagent_hook`:** `name` (Required), plus Computed attributes
  covering every resource attribute above.
- **`data.sreagent_hooks`:** Computed `hooks` list sorted by `name` using the
  same item attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- `ValidateConfig` enforces prompt/command exclusivity, script shebangs,
  `PostToolUse` matcher requirement, `Stop`-only `max_rejections`, and
  `Start`-only `sources` at plan time.
- Uses static schema defaults for `activation_mode` (`"always"`) and `timeout`
  (`30`), and preserves prior `name` casing whenever `env.Name` matches
  case-insensitively.

## Observed Server Behavior (Verified 2026-12-14)

- The server defaults omitted `activationMode` to `"always"` and `hook.timeout`
  to `30`, and echoes configured `failMode` casing verbatim.
- `PostToolUse` requires `matcher` server-side, while `PreToolUse` accepts an
  optional `matcher`.
- The server validates `sources` against its trigger-source enum; the provider
  validates only non-blank elements on `Start` hooks so new source types work
  without a provider release.
- Per-subagent embedded hooks (`subagent.properties.hooks`) are separate from
  global hooks and are out of scope for `sreagent_hook`.
