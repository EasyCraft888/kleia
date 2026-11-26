# Install a plugin

Kleia installs a plugin from a zip you already have.

1. Open Settings, then Plugins, and choose the zip.
2. Kleia lists the plugin's tools and the module tools it wants to call.
   A tool is named `local.` followed by the plugin id and the tool name
   (`local.weather.forecast`). A plugin that depends on other plugins also
   lists them, with the versions it needs, and the tools of theirs it may
   call.
3. Accept or cancel. Cancelling installs nothing and leaves an installed
   version where it is.
4. An update asks again only when the plugin wants a new capability, a
   new module tool or a new dependency, or shares a new tool with other
   plugins.
   Declining keeps the installed version.
5. A new plugin tool stays to confirm until you change it under Permissions.
   Installing a plugin does not write a permission rule.

An unsigned plugin is marked local, not reviewed. A plugin signed by an
author you have not accepted is marked unknown author. A trusted author has
no badge.

## Plugins that depend on other plugins

A plugin can depend on other plugins and call some of their tools. Install
the plugins it depends on first: the install is refused, naming the
missing plugin, when

- a plugin it depends on is not installed;
- the installed version is not one it accepts (it asks for `^1.0.0`, and
  `2.1.0` is installed);
- the plugins would end up depending on themselves in a loop.

A plugin only calls the tools the plugins it depends on choose to share.
A shared tool can be kept for plugins alone: the assistant then never sees
it. Each such call goes through Permissions like any other: a tool to
confirm still asks you, and the approval window shows which plugin asked.

Kleia runs the plugin you just installed. Until it starts every installed
plugin when it opens, a plugin whose dependency is not running gets an
error from that dependency's tools.

## For plugin authors

`plugin.yaml` declares the plugins it depends on, and the tools it shares:

```yaml
capabilities: [modules]
dependencies:
  - id: contacts
    version: "^1.0.0"   # 1.2.3 (that version), ~1.2.3 (1.2.x) or ^1.2.3 (1.x)
exports:
  lookup: plugins       # other plugins only
  share: both           # other plugins and the assistant
```

A plugin's own `version` is written `MAJOR.MINOR.PATCH` (`1.4.0`). A plugin
with dependencies needs the `modules` capability. A tool absent
from `exports` is for the assistant only. An export must name a tool the
plugin lists, or the install is refused.
