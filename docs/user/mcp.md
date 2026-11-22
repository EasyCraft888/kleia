# MCP servers

MCP servers give the assistant more tools: a server for your issue tracker,
your calendar, a database… Kleia speaks the Model Context Protocol (MCP),
so any MCP server can be plugged in, without a dedicated module.

A server is either:

- a **local program**, which Kleia starts on your computer (for example
  `npx -y @modelcontextprotocol/server-github`); it can read and change what
  your user account can;
- a **remote server**, reached at an address (`https://…`): the arguments
  of every call, and the data they contain, **leave your computer**.

Only add servers you trust.

## Add a server

In **Settings → MCP servers**, click **Add a server**:

1. an **Identifier**: lowercase letters, digits and `_` (`github`). It
   prefixes the server's tools: its `search-issues` tool becomes
   `github.search_issues`;
2. an optional **Name**, shown in the settings;
3. the **Kind**: **Local program** (a **Command**, its **Arguments**, one per
   line, and **Environment variables**) or **Remote server** (an
   **Address** and **Headers**);
4. tick **Secret** on a variable or a header that holds a token or an API
   key (`GITHUB_TOKEN`, `Authorization`): its value is typed masked and saved
   to the system keychain, never to the configuration file.

The server starts at once. A local program only gets the variables you list,
plus what any program needs to run (`PATH`, `HOME`, the language…); if the
command is not found, give its full path (`/usr/local/bin/npx`).

## Status and tools

Each server shows its state: **Running**, **Starting**, **Failed** (it could
not start, or did not answer as an MCP server), **Stopped** (it stopped
while running) or **Disabled**, with the reason when it is down. A server
that fails or stops is started again after a delay that grows each time
(1 second, 2, 4… up to a minute); while it is down, its tools are not
offered to the assistant. The other servers keep working.

Below, the server's tools, under the name the assistant sees. A tool Kleia
cannot take (its arguments are described in a way Kleia does not support,
or its name is already taken) is shown with the reason and is not offered.
When the server changes its list of tools, the list follows.

## What the assistant may do

Kleia cannot check what an MCP server does, nor what it returns:

- every call of an MCP tool asks for your validation, until you set its rule
  in **Settings → Permissions** (for example `github.*` on Automatic, see
  [Validating actions](validation.md));
- what a server returns is external content: it taints the conversation,
  and then every action asks for your validation (see
  [External content](external-content.md)).

The arguments are checked before the server is called; a call you refuse
never reaches it. A call that takes too long is stopped, and the server is
told.

## Disable or remove a server

Turn off the switch of a server to stop it without forgetting it. The bin
removes it, after a confirmation, and deletes its secrets from the keychain.

## In the configuration file

The servers are kept in the configuration file, without their secrets:

```yaml
mcp:
  servers:
    - id: github
      name: GitHub
      transport: stdio
      command: npx
      args: [-y, "@modelcontextprotocol/server-github"]
      env:
        - name: GITHUB_TOKEN
          secret: true      # the value is in the keychain
      enabled: true
    - id: linear
      transport: http
      url: https://mcp.linear.app/mcp
      headers:
        - name: Authorization
          secret: true
```
