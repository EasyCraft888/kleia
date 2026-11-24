# language: en
@E8-8
Feature: MCP servers in the settings
  The "MCP servers" section lists the servers the user declared, with their
  status, the translated error of a failing one and their tools, folded
  under a "Tools (n)" button so a long list does not fill the page. A server
  is added as a local program (command, arguments, environment) or a remote
  server (address, headers); a secret value is typed masked and goes to the
  keychain. A remote server warns that data leaves the computer. A server
  can be disabled, or removed after a confirmation.

  Background:
    Given the MCP servers:
      | id      | name    | transport | state   | error       | tool                 |
      | github  | GitHub  | stdio     | running |             | github.search_issues |
      | weather | Weather | http      | crashed | mcp.crashed |                      |

  Scenario: the servers are listed with their status, their error and their tools
    When I open the section "MCP servers"
    Then the server "GitHub" shows "Running" and its tools folded under "Tools (1)"
    When I unfold "Tools (1)" of "GitHub"
    Then the server "GitHub" shows the tool "github.search_issues"
    When I fold "Tools (1)" of "GitHub"
    Then the server "GitHub" hides the tool "github.search_issues"
    And the server "Weather" shows "Stopped" and "The server “weather” stopped. Kleia restarts it shortly."

  Scenario: a remote server warns that data leaves the computer
    When I open the section "MCP servers"
    Then the server "Weather" shows "Remote server: the arguments of every call and the data they contain leave your computer."
    And the server "GitHub" does not warn that data leaves the computer

  Scenario: the form of a remote server warns and masks a secret header
    When I fill the form of the remote server "linear" at "https://mcp.linear.app/mcp" with the secret header "Authorization" set to "Bearer tok"
    Then the form shows "Remote server: the arguments of every call and the data they contain leave your computer."
    And the value of the header "Authorization" is masked
    When I click "Add the server"
    Then the server "linear" is added over "http" at "https://mcp.linear.app/mcp" with the secret header "Authorization" set to "Bearer tok"

  Scenario: add a local server with its arguments and a secret variable
    When I add the local server "files_srv" running "npx" with the arguments "-y" and "files-mcp" and the secret variable "API_TOKEN" set to "t-1"
    Then the server "files_srv" is added over "stdio" running "npx" with the arguments "-y, files-mcp" and the secret variable "API_TOKEN" set to "t-1"

  Scenario: disable a server
    When I open the section "MCP servers"
    And I turn off "Enable GitHub"
    Then the server "github" is saved disabled

  Scenario: remove a server after a confirmation
    When I open the section "MCP servers"
    And I click "Remove Weather"
    Then the dialog "Remove the server Weather?" asks for a confirmation
    When I click "Remove"
    Then the server "weather" is removed
