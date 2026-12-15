# Resource Contract Specification: `sreagent_plugin_installation`

`sreagent_plugin_installation` manages a plugin installed from a connected
`sreagent_plugin_marketplace` on an Azure SRE Agent data-plane instance.
Companion data sources are `data.sreagent_plugin_installation` (single lookup
by `name`) and `data.sreagent_plugin_installations` (sorted list of all plugin
installations).

Shared transport, HTML/404 guards, empty-body guards, import validation,
external-ownership hooks, and retry rules are defined in [README.md](README.md).

## Lifecycle Semantics

- **Real install pipeline on Create:** `Create` invokes
  `POST /api/v2/plugins/marketplaces/{marketplaceName}/plugins/{pluginName}/install`,
  which resolves the plugin from the cloned marketplace manifest, copies its
  skills into the agent workspace, records `imported_skills`, captures the
  pinned `source_commit`, and creates the installation document with the
  server-generated identifier `<marketplace_name>_<plugin_name>`.
- **Marketplace clone readiness:** Immediately after creating a
  `sreagent_plugin_marketplace`, the agent clones the repository asynchronously
  (`cloneStatus: "Cloning"` -> `"Ready"`). Before calling the install endpoint,
  the client polls `GET /api/v2/extendedAgent/pluginMarketplaces/{marketplaceName}`
  while `cloneStatus` is `"Cloning"` so a marketplace and installation declared
  in the same `terraform apply` succeed reliably without manual delays.
- **In-place `auto_update` updates:** `Update` toggles `autoUpdate` in place via
  a read-modify-write `PUT /api/v2/plugins/installations/{name}` that preserves
  the stored `metadata` (including `tags`) and `spec` identity, leaving
  `source_commit` and `imported_skills` untouched.
- **Force replacement on source change:** Changing `marketplace_name` or
  `plugin_name` forces replacement (`RequiresReplace()`), because the server
  rejects source-identity changes on `PUT` and requires uninstall plus fresh
  install.
- **Uninstall on Delete:** `Delete` calls
  `DELETE /api/v2/plugins/installations/{name}`, which removes the installation
  record and deletes all skills imported by that installation. Manually
  configured connectors are left intact (loose connector association).
- **Standalone / direct installs deferred:** Direct URL installs
  (`POST /api/v2/plugins/install-direct`) with per-installation PAT credentials
  are out of scope for v0.1 so plaintext secrets are never stored in Terraform
  state. Existing standalone installations are still readable through
  `data.sreagent_plugin_installation` and `data.sreagent_plugin_installations`.

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/plugins/installations` |
| Read | `GET /api/v2/plugins/installations/{name}` |
| Install (Create) | `POST /api/v2/plugins/marketplaces/{marketplaceName}/plugins/{pluginName}/install` |
| Update (`autoUpdate`) | `PUT /api/v2/plugins/installations/{name}` |
| Delete | `DELETE /api/v2/plugins/installations/{name}` |

### JSON Payload Shapes

Install request (`POST /api/v2/plugins/marketplaces/{marketplaceName}/plugins/{pluginName}/install`):

```json
{
  "autoUpdate": false
}
```

Install response (`PluginInstallResult`):

```json
{
  "success": true,
  "error": null,
  "skipped": false,
  "installationName": "contoso-plugins_plugin-authoring",
  "skillCount": 3,
  "importedSkills": [
    {
      "skillName": "add-plugin",
      "sourceSkillName": "add-plugin",
      "sourceSkillSubDir": "skills"
    }
  ]
}
```

Read response (`GET /api/v2/plugins/installations/{name}`):

```json
{
  "metadata": {
    "name": "contoso-plugins_plugin-authoring",
    "tags": null,
    "createdAt": "2026-12-15T20:14:45.7551869Z",
    "updatedAt": "2026-12-15T20:14:45.755187Z"
  },
  "spec": {
    "marketplaceName": "contoso-plugins",
    "pluginName": "plugin-authoring",
    "description": "Scaffold and prepare contributions to this plugin marketplace.",
    "version": "0.1.0",
    "source": {
      "type": "relative",
      "repo": "contoso/sre-plugins",
      "url": "./plugins/plugin-authoring",
      "ref": null,
      "sha": null,
      "credentials": null
    },
    "importedSkills": [
      {
        "skillName": "add-plugin",
        "sourceSkillName": "add-plugin",
        "sourceSkillSubDir": "skills",
        "importedAt": "2026-12-15T20:14:45.7509952Z"
      }
    ],
    "mcpServers": null,
    "sourceCommit": "83857471d6783b43728344f8f142ef8daa5653b0",
    "autoUpdate": false,
    "lastAutoUpdateAt": null,
    "autoUpdateError": null,
    "autoUpdateRef": null
  },
  "mcpConnectorStatus": {
    "knownStatus": true,
    "configured": [],
    "missing": [],
    "setupRequired": false
  }
}
```

## Resource Schema (`sreagent_plugin_installation`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `marketplace_name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Name of the connected `sreagent_plugin_marketplace`. |
| `plugin_name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Plugin name declared in the marketplace manifest. |
| `auto_update` | `bool` | Optional, Computed | Default `false` | None | Enables the background auto-update job. Mutable in place. |
| `name` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Server-generated installation identifier (`<marketplace_name>_<plugin_name>`), used as the import ID. |
| `description` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Plugin description resolved from the manifest at install time, or null when unset. |
| `version` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Plugin version resolved from the manifest at install time, or null when unset. |
| `source_type` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Resolved source type (`relative`, `github`, or `git-url`). |
| `source_repo` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Resolved source repository identity, or null when unset. |
| `source_url` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Resolved plugin source URL or relative path, or null when unset. |
| `source_commit` | `string` | Computed | `UseStateForUnknown()` | N/A (read-only) | Git commit SHA pinned at install time. |
| `imported_skills` | `list(object({ skill_name = string, source_skill_name = string, source_skill_sub_dir = string }))` | Computed | `UseStateForUnknown()` | N/A (read-only) | Skills materialized by the install pipeline, sorted by `skill_name`. |

Volatile point-in-time status fields (`mcpConnectorStatus`, `lastAutoUpdateAt`,
`autoUpdateError`, `autoUpdateRef`) are excluded from the managed resource
schema so connector registry edits or background auto-update status stamps do
not cause spurious diffs on subsequent `terraform plan` runs.

## Data Source Schemas

- **`data.sreagent_plugin_installation`:** `name` (Required, validated with
  `ExtensionName`), Computed attributes covering every resource attribute above,
  plus point-in-time read-only status attributes: `last_auto_update_at`,
  `auto_update_error`, `auto_update_ref`, and `mcp_connector_status`
  (`known_status`, `configured`, `missing`, `setup_required`).
- **`data.sreagent_plugin_installations`:** Computed `plugin_installations` list
  sorted deterministically by `name` using the same item attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared transport, HTML/404, empty-200, retry, and import
  validation behaviors documented in [README.md](README.md).
- `Create` runs a pre-flight `GET /api/v2/plugins/installations/{marketplaceName}_{pluginName}`
  before installing. If an installation already exists, `Create` fails with an
  error directing the user to `terraform import` instead of silently overwriting
  the existing installation.
- `Create` polls `GET /api/v2/extendedAgent/pluginMarketplaces/{marketplaceName}`
  while `cloneStatus` is `"Cloning"` and fails fast if `cloneStatus` is
  `"Failed"`. If the marketplace lookup returns HTTP `404` or route-unavailable,
  `Create` falls through to `POST .../install` so the install endpoint returns
  the authoritative error.
- After `POST .../install` returns `success: true`, `Create` re-reads
  `GET /api/v2/plugins/installations/{installationName}` to populate all
  computed attributes (`source_commit`, `imported_skills`, `description`,
  `version`, and `source_*`).
- `Update` performs a read-modify-write `PUT /api/v2/plugins/installations/{name}`
  preserving all existing `metadata` and `spec` fields (including unmodeled
  fields such as `tags`), changing only `spec.autoUpdate`, and re-reads via
  `GET` to return fresh state.
- `imported_skills` is sorted deterministically by `skill_name` (then
  `source_skill_name`, `source_skill_sub_dir`) so API list order cannot cause
  state drift.
- `Read` preserves prior casing for `name`, `marketplace_name`, and
  `plugin_name` when server values match case-insensitively.

## Observed Server Behavior (Verified 2026-12-15)

- Verified against a live Azure SRE Agent instance using a temporary marketplace
  pointing to `github/plugin-marketplace-starter`.
- Immediately after `PUT /api/v2/extendedAgent/pluginMarketplaces/{name}`,
  `cloneStatus` is `"Cloning"` and transitions to `"Ready"` within a few
  seconds. `GET /api/v2/plugins/marketplaces/{name}/resolve` returns HTTP `200`
  with `{"success": true, "plugins": [...]}` once `"Ready"`.
- `POST /api/v2/plugins/marketplaces/{marketplaceName}/plugins/{pluginName}/install`
  with `{"autoUpdate": false}` returns HTTP `200` with `PluginInstallResult`
  containing `success: true`, `skipped: false`,
  `installationName: "<marketplaceName>_<pluginName>"`, `skillCount`, and
  `importedSkills`. On validation or clone-not-ready errors, the endpoint
  returns HTTP `400` with `PluginInstallResult` (`success: false`, `error`).
- `GET /api/v2/plugins/installations/{name}` returns HTTP `200` with
  `metadata`, `spec` (including populated `sourceCommit`, `importedSkills`,
  `source`, `description`, `version`, and `autoUpdate`), and
  `mcpConnectorStatus`. `GET /api/v2/plugins/installations` returns HTTP `200`
  with `{"value": [...]}`. Missing installations return HTTP `404`
  (`application/problem+json`).
- Imported skills immediately appear at
  `GET /api/v2/extendedAgent/skills/{skillName}` with
  `sourcePluginInstallation` set to the installation name.
- `PUT /api/v2/plugins/installations/{name}` accepts `{metadata, spec}` and
  updates `spec.autoUpdate` in place (HTTP `200`), preserving `sourceCommit`,
  `importedSkills`, `source`, `createdAt`, `description`, and `version`. The
  PUT response omits `mcpConnectorStatus`; a subsequent `GET` returns the full
  `PluginInstallationResponse`.
- `DELETE /api/v2/plugins/installations/{name}` returns HTTP `202` on first
  delete, immediately removing both the installation (subsequent `GET` returns
  HTTP `404`) and all imported skills (each skill `GET` returns HTTP `404`).
  Repeat `DELETE` of an absent installation returns HTTP `204`.
