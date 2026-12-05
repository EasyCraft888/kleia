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

## Suggested servers

Under your servers, **Settings → MCP servers** suggests well-known ones,
ready to add:

| Server | Kind | What you do |
|---|---|---|
| Notion, Linear, Atlassian (Jira, Confluence), GitHub, monday.com, ClickUp, Miro, Canva, Calendly, Granola, Attio, Close, Intercom, Airtable, Stripe, PayPal | remote server | sign in with your account |
| Asana | remote server | sign in, with an app of yours (see [Your own OAuth client](#your-own-oauth-client)) |
| GitHub (token) | remote server | type a personal access token |
| n8n | remote server | type the address of your n8n, then sign in (see [n8n](#n8n)) |
| n8n (token) | remote server | type the address of your n8n and its MCP access token |
| HubSpot | local program | type a private app access token |
| Slack | local program | type a user OAuth token (see [Slack](#slack)) |
| Notion (local) | local program | type an integration token |
| Playwright (a web browser) | local program | nothing |
| Time (time zones) | local program | nothing |

For a server you sign in to, click **Add …**, then **Sign in with …**: your
browser opens its consent page (see [Sign in with OAuth](#sign-in-with-oauth)).
For the others, click **Add …**, paste the token (it is typed masked and saved to the
system keychain), then **Add the server**. Kleia starts the exact version of
the server it was tested with. Once added, it is an ordinary server: its
tools ask for your validation like any other. **Custom setup** opens the
full form below, filled from the suggestion.

The local programs need **Node.js** (`npx`) or **uv** (`uvx`). When Kleia
cannot find them, the suggestion says so. A desktop app does not always see
the programs a terminal sees: if Node.js is installed but not found, use
**Custom setup** and give the full path of `npx` (`/opt/homebrew/bin/npx`).

### n8n

The n8n server is your own instance, on n8n Cloud or hosted by you: it lets
the assistant search the workflows you made available and run them. In n8n:

1. **Settings → Instance-level MCP**: enable MCP access (an owner or admin of
   the instance does it once);
2. open each workflow the assistant may use and make it available in MCP.

In Kleia, click **Add n8n**, type the address of your n8n
(`https://you.app.n8n.cloud`, or `http://localhost:5678` for an instance on
your computer), then **Sign in with n8n**: your browser opens the consent
page of your n8n. You can also paste the full server address n8n shows,
ending in `/mcp-server/http`. The clients signed in this way are listed, and
can be revoked, in n8n under **Settings → Instance-level MCP**.

The sign-in needs an `https` address, or an instance on your computer. For an
n8n of your local network in plain `http` (`http://192.168.1.20:5678`), or if
the sign-in fails, use **n8n (token)**: type the address and paste the
**access token** shown in n8n under the connection details. Generating a new
token in n8n revokes the previous one: remove the server in Kleia and add it
again with the new token.

### Slack

The Slack server runs on your computer and reaches your workspace with a
**user OAuth token** (`xoxp-…`), so the assistant sees what your account
sees. To get one:

1. at [api.slack.com/apps](https://api.slack.com/apps), **Create New App →
   From scratch**, in your workspace;
2. under **OAuth & Permissions → User Token Scopes**, add `channels:history`,
   `channels:read`, `groups:history`, `groups:read`, `im:history`,
   `im:read`, `mpim:history`, `mpim:read`, `users:read` and `search:read`;
3. **Install to Workspace** (an admin may have to approve it), then copy the
   **User OAuth Token**.

In Kleia, click **Add Slack** and paste the token. The assistant can list
channels, read messages and threads, and search them. Posting a message is
off: to allow it, open **Custom setup** and add the variable
`SLACK_MCP_ADD_MESSAGE_TOOL`, set to `true` or to a comma-separated list of
channel IDs. Every post then asks for your validation like any other tool.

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

## Sign in with OAuth

Many remote servers do not take a pasted token: you sign in to them with
your account, as on their website. For such a server, choose **OAuth
sign-in** under **Authentication** instead of **Headers**:

1. leave **Client ID** empty: Kleia registers itself with the server;
2. click **Add the server**: your browser opens the server's consent page;
3. approve the access. Back in Kleia, the server shows **Signed in** and
   starts.

Kleia keeps the session in the system keychain, never in the configuration
file, and renews it on its own: the next time Kleia starts, the server is
signed in without opening the browser. **Cancel the sign-in** gives up a
sign-in in progress.

When the session expires or you revoke Kleia's access on the server's
website, the server shows **Sign-in required** and stops trying: click
**Sign in** on its card to sign in again. **Sign out** deletes the session
from the keychain; removing the server does too.

### Your own OAuth client

A few servers do not let Kleia register itself (Asana, for example): the
sign-in then says so. Create an app on the server's developer console,
declare the redirect URI `http://127.0.0.1:53134`, and type the app's
**Client ID** and **Client secret** in the form. The secret is typed masked
and saved to the keychain.

GitHub needs nothing of the kind: Kleia signs in with its own GitHub app,
which GitHub asks you to authorize. Rather type a personal access token? Use
**GitHub (token)**.

## Status and tools

Each server shows its state: **Running**, **Starting**, **Failed** (it could
not start, or did not answer as an MCP server), **Stopped** (it stopped
while running), **Sign-in required** (see above) or **Disabled**, with the
reason when it is down. A server
that fails or stops is started again after a delay that grows each time
(1 second, 2, 4… up to a minute); while it is down, its tools are not
offered to the assistant. The other servers keep working.

Below, the server's tools, folded under **Tools (n)**: click it to unfold or
fold them. Each tool shows the name the assistant sees. A tool Kleia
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
    - id: notion
      transport: http
      url: https://mcp.notion.com/mcp
      auth: oauth           # the session is in the keychain
      # oauthClientId: …    # only with an OAuth client of your own
```

The id of a server prefixes its tools (`github.search_issues`), so a server
cannot take the name of one of Kleia's own modules, on or off: `files`,
`notes`, `email`, `gh`, `bash`, `core`… Adding one is refused. A server
saved with such an id by an older version stays in the file, with its
secrets, but is not started: Kleia tells you at launch, and the server shows
why in **Settings → MCP servers**. Add it again under another id, then
remove the old one.
