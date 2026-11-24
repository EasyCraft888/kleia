# language: en
@E8-9
Feature: Catalog of MCP servers in the settings
  Under the declared servers, the "MCP servers" section suggests well-known
  servers. Each one tells whether it is remote, already added, or needs a
  program missing from the computer. Adding one asks only for its token,
  typed masked; "Custom setup" opens the full form filled from the preset.
  A server the user hosts (n8n) also asks for the address of their instance.

  Background:
    Given the catalog:
      | id           | name           | transport | runtime | runtime missing | added | input              |
      | notion_local | Notion (local) | stdio     | npx     | no              | no    | NOTION_TOKEN       |
      | github_token | GitHub (token) | http      |         | no              | yes   | Authorization      |
      | time         | Time           | stdio     | uvx     | yes             | no    |                    |
      | n8n_token    | n8n (token)    | http      |         | no              | no    | url, Authorization |

  Scenario: the catalog shows what each server needs
    When I open the section "MCP servers"
    Then the suggested server "GitHub (token)" shows "Remote" and "Added"
    And the button "Add GitHub (token)" is disabled
    And the suggested server "Time" shows "Needs uv: “uvx” was not found."

  Scenario: add a suggested server with its token
    When I open the section "MCP servers"
    And I click "Add Notion (local)"
    And I type "ntn_123" in "Integration token (Notion → Settings → Integrations)"
    Then the token field is masked
    When I click "Add the server"
    Then the preset "notion_local" is added with "NOTION_TOKEN" set to "ntn_123"
    And the dialog closes

  Scenario: a refused suggested server shows its error in the dialog
    Given the backend refuses the preset with "mcp.duplicate_server"
    When I open the section "MCP servers"
    And I click "Add Notion (local)"
    And I type "ntn_123" in "Integration token (Notion → Settings → Integrations)"
    And I confirm with "Add the server"
    Then the dialog shows "A server already has the identifier “notion_local”."

  Scenario: a custom setup starts from the suggested server
    When I open the section "MCP servers"
    And I click "Add Notion (local)"
    And I choose "Custom setup"
    Then the form "Add an MCP server" is filled with the identifier "notion_local" and the command "npx"

  @E8-10
  Scenario: n8n with a token asks for the address of the instance and its token
    When I open the section "MCP servers"
    And I click "Add n8n (token)"
    Then the field "Address of your n8n (https://you.app.n8n.cloud)" is in clear
    And the field "MCP access token (n8n → Settings → Instance-level MCP)" is masked
    And the button "Add the server" is disabled
    When I type "https://acme.app.n8n.cloud" in "Address of your n8n (https://you.app.n8n.cloud)"
    And I type "tok_1" in "MCP access token (n8n → Settings → Instance-level MCP)"
    And I confirm with "Add the server"
    Then the preset "n8n_token" is added with "url" set to "https://acme.app.n8n.cloud" and "Authorization" set to "tok_1"
