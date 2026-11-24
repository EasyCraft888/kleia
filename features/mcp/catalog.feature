# language: en
@E8-9
Feature: Catalog of MCP servers
  The settings offer well-known MCP servers, ready to add (ADR 0043). A
  preset is a pre-filled server: its package is pinned to a version, the
  user types only its token, and once added it is an ordinary MCP server,
  with the same validation, keychain and security core. A local preset tells
  when the program it starts with (npx, uvx) is not on Kleia's PATH.

  Scenario: a preset is added with its token, kept in the keychain
    Given the MCP settings
    When the user adds the preset "notion_local" with "NOTION_TOKEN" set to "ntn_123"
    Then the settings hold the server "notion_local" running "npx" with the arguments "-y, @notionhq/notion-mcp-server@2.6.1"
    And the settings file does not contain "ntn_123"
    And the keychain holds "ntn_123" under the reference "mcp/notion_local/env/notion_token"
    And the server "notion_local" is started with the variable "NOTION_TOKEN" set to "ntn_123"

  Scenario: Slack is added with a user token, kept in the keychain
    Given the MCP settings
    When the user adds the preset "slack" with "SLACK_MCP_XOXP_TOKEN" set to "xoxp-1"
    Then the settings hold the server "slack" running "npx" with the arguments "-y, slack-mcp-server@1.3.0"
    And the settings file does not contain "xoxp-1"
    And the keychain holds "xoxp-1" under the reference "mcp/slack/env/slack_mcp_xoxp_token"
    And the server "slack" is started with the variable "SLACK_MCP_XOXP_TOKEN" set to "xoxp-1"

  Scenario: the bearer prefix of a remote preset is added once
    Given the MCP settings
    When the user adds the preset "github_token" with "Authorization" set to "ghp_1"
    Then the keychain holds "Bearer ghp_1" under the reference "mcp/github_token/header/authorization"
    And the server "github_token" is started with the header "Authorization" set to "Bearer ghp_1"

  Scenario: the catalog tells which presets are added and which runtime is missing
    Given the MCP settings
    And "npx" is on the PATH but not "uvx"
    When the user adds the preset "playwright" with nothing
    Then the catalog shows:
      | preset       | added | runtime missing |
      | playwright   | yes   | no              |
      | notion_local | no    | no              |
      | time         | no    | yes             |
      | github_token | no    | no              |
      | n8n          | no    | no              |
      | n8n_token    | no    | no              |

  Scenario Outline: a preset is refused (<case>)
    Given the MCP settings
    And the user added the preset "playwright" with nothing
    When the user adds the preset "<preset>" with nothing
    Then the preset is refused with "<code>"

    Examples:
      | case          | preset       | code                 |
      | missing token | notion_local | mcp.missing_secret   |
      | already added | playwright   | mcp.duplicate_server |
      | unknown       | nope         | mcp.unknown_preset   |

  @E32-3
  Scenario: an OAuth preset is added signed out, waiting for a sign-in
    Given the MCP settings
    When the user adds the preset "linear" with nothing
    Then the settings hold the OAuth server "linear" at "https://mcp.linear.app/mcp"
    And the server "linear" waits for a sign-in
    And no consent page was opened

  @E32-3
  Scenario: a preset that needs the user's own client keeps its secret in the keychain
    Given the MCP settings
    When the user adds the preset "asana" with the client "app-1" and the secret "shh"
    Then the settings hold the OAuth server "asana" at "https://mcp.asana.com/v2/mcp" with the client "app-1"
    And the settings file holds no "shh"
    And the keychain holds "shh" under the reference "mcp/asana/oauth/clientsecret"

  @E8-11
  Scenario: GitHub signs in with Kleia's own OAuth app
    GitHub lets no client register itself: Kleia ships its own OAuth app
    (ADR 0049). The user types nothing; the server waits for a sign-in, and
    neither the settings nor the keychain hold the app's secret.
    Given a build with Kleia's own GitHub app
    And the MCP settings
    Then the catalog offers "github" with no field to fill
    When the user adds the preset "github" with nothing
    Then the settings hold the OAuth server "github" at "https://api.githubcopilot.com/mcp/"
    And the server "github" waits for a sign-in
    And no consent page was opened
    And the settings file holds no "kleia-gh-shh"
    And the keychain holds no client secret for "github"

  @E8-11
  Scenario: a build without Kleia's GitHub app does not offer GitHub's sign-in
    The personal access token preset stays.
    Given the MCP settings
    Then the catalog has no preset "github"
    When the user adds the preset "github" with nothing
    Then the preset is refused with "mcp.unknown_preset"

  @E32-3 @network
  Scenario: every OAuth preset still signs in the way Kleia expects
    The servers change upstream: run with -godog.tags=@network to check that
    each OAuth preset still asks for a sign-in, names its authorization
    server, and lets Kleia register itself unless it needs the user's client
    or Kleia's own (GitHub).
    A preset at the address of the user's own instance (n8n) has no server
    to ask: it is left out.
    When Kleia asks every OAuth preset of the catalog for its sign-in
    Then each one answers with an authorization server
    And each one that needs no client of the user's or Kleia's allows dynamic client registration

  @E8-10
  Scenario Outline: n8n is added at the address of the user's instance, waiting for a sign-in (<case>)
    The address of n8n is the user's own instance: n8n Cloud or self-hosted.
    The user types it, or pastes the full address n8n shows; the server then
    signs in with OAuth, Kleia registering itself with it.
    Given the MCP settings
    When the user adds the preset "n8n" with "url" set to "<address>"
    Then the settings hold the OAuth server "n8n" at "<url>"
    And the server "n8n" waits for a sign-in
    And no consent page was opened

    Examples:
      | case             | address                                    | url                                        |
      | instance address | https://acme.app.n8n.cloud/                | https://acme.app.n8n.cloud/mcp-server/http |
      | full address     | https://acme.app.n8n.cloud/mcp-server/http | https://acme.app.n8n.cloud/mcp-server/http |
      | self-hosted      | http://localhost:5678                      | http://localhost:5678/mcp-server/http      |

  @E8-10
  Scenario Outline: n8n is added with an access token instead of a sign-in (<case>)
    The token of n8n is a bearer header kept in the keychain.
    Given the MCP settings
    When the user adds the preset "n8n_token" with:
      | url           | <address> |
      | Authorization | tok_1     |
    Then the settings hold the remote server "n8n_token" at "<url>"
    And the settings file does not contain "tok_1"
    And the keychain holds "Bearer tok_1" under the reference "mcp/n8n_token/header/authorization"
    And the server "n8n_token" is started with the header "Authorization" set to "Bearer tok_1"

    Examples:
      | case             | address                    | url                                        |
      | instance address | https://acme.app.n8n.cloud | https://acme.app.n8n.cloud/mcp-server/http |
      | self-hosted      | http://192.168.1.20:5678/  | http://192.168.1.20:5678/mcp-server/http   |

  @E8-10
  Scenario Outline: n8n is refused (<case>)
    Given the MCP settings
    When the user adds the preset "<preset>" with:
      | url           | <address> |
      | Authorization | <token>   |
    Then the preset is refused with "<code>"

    Examples:
      | case                     | preset    | address                    | token | code               |
      | missing address          | n8n       |                            |       | mcp.invalid_server |
      | missing token            | n8n_token | https://acme.app.n8n.cloud |       | mcp.missing_secret |
      | missing address, token   | n8n_token |                            | tok_1 | mcp.invalid_server |
      | invalid address          | n8n_token | acme.app.n8n.cloud         | tok_1 | mcp.invalid_server |
