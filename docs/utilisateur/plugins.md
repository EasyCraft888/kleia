# Install a plugin

Kleia installs a plugin from a zip you already have.

1. Open Settings, then Plugins, and choose the zip.
2. Kleia lists the plugin's tools and the module tools it wants to call.
   A tool is named `local.` followed by the plugin id and the tool name
   (`local.weather.forecast`).
3. Accept or cancel. Cancelling installs nothing and leaves an installed
   version where it is.
4. An update asks again only when the plugin wants a new capability or a
   new module tool. Declining keeps the installed version.
5. A new plugin tool stays to confirm until you change it under Permissions.
   Installing a plugin does not write a permission rule.

An unsigned plugin is marked local, not reviewed. A plugin signed by an
author you have not accepted is marked unknown author. A trusted author has
no badge.
