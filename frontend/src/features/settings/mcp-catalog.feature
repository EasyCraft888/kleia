# language: en
@E8-9
Feature: Catalog of MCP servers in the settings
  Under the declared servers, the "MCP servers" section suggests well-known
  servers. Each one tells whether it is remote, already added, or needs a
  program missing from the computer. Adding one asks only for its token,
  typed masked; "Custom setup" opens the full form filled from the preset.

  Background:
    Given the catalog:
      | id           | name           | transport | runtime | runtime missing | added | input         |
      | notion_local | Notion (local) | stdio     | npx     | no              | no    | NOTION_TOKEN  |
      | github       | GitHub         | http      |         | no              | yes   | Authorization |
      | time         | Time           | stdio     | uvx     | yes             | no    |               |

  Scenario: the catalog shows what each server needs
    When I open the section "MCP servers"
    Then the suggested server "GitHub" shows "Remote" and "Added"
    And the button "Add GitHub" is disabled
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
