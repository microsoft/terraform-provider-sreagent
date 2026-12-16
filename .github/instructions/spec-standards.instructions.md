---
applyTo: "spec/**"
---

# Resource Contract Specification Standards

Each `spec/resources/<name>.md` records the public wire contract for one
resource and its companion data sources.

- Exclude internal `.cs` filenames, internal repo URLs, internal feature flag
  names, and real tenant or subscription IDs.
- Remove all `TODO:` markers before opening a PR (`providertool check` fails
  on any remaining `TODO:`).
- Record verified HTTP routes, JSON payload shapes, attribute modifiers, and
  dated live-probe observations.
- For preview resources, add a `> **Preview:**` callout noting that
  `preview = true` (`SREAGENT_PREVIEW=true`) is required.
