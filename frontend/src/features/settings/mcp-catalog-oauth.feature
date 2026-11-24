# language: en
@E32-3
Feature: OAuth servers in the catalog
  The catalog also suggests remote servers that sign in with OAuth
  (ADR 0044). They ask for no token: adding one opens its sign-in in the
  browser. A server that lets no client register itself asks for the ID and
  secret of the user's own app, and shows the redirect URI to declare. A
  server the user hosts (n8n) first asks for the address of their instance.

  Background:
    Given the OAuth presets:
      | id     | name   | needs client | typed address |
      | linear | Linear | no           | no            |
      | asana  | Asana  | yes          | no            |
      | n8n    | n8n    | no           | yes           |

  Scenario: the catalog marks the servers that sign in
    When I open the section "MCP servers"
    Then the suggested server "Linear" shows "Sign-in"

  Scenario: adding an OAuth server signs in to it
    When I open the section "MCP servers"
    And I click "Add Linear"
    Then the dialog shows "You sign in with your Linear account in your browser; Kleia keeps the session in the system keychain."
    When I click "Sign in with Linear"
    Then the preset "linear" is added with nothing
    And the sign-in of "linear" starts

  Scenario: a server that needs the user's own app
    When I open the section "MCP servers"
    And I click "Add Asana"
    Then the dialog shows "Create an app on the developer console of Asana, declare the redirect URI http://127.0.0.1:53134, then type its client ID and secret."
    And the button "Sign in with Asana" is disabled
    When I type "app-1" in "Client ID of your app" and "shh" in "Client secret of your app"
    Then the field "Client secret of your app" is masked
    When I click "Sign in with Asana"
    Then the preset "asana" is added with the client "app-1" and the secret "shh"
    And the sign-in of "asana" starts

  @E8-10
  Scenario: a server the user hosts asks for its address, then signs in
    When I open the section "MCP servers"
    And I click "Add n8n"
    Then the field "Address of your n8n (https://you.app.n8n.cloud)" is in clear
    And the button "Sign in with n8n" is disabled
    When I type "https://acme.app.n8n.cloud" in "Address of your n8n (https://you.app.n8n.cloud)"
    And I confirm with "Sign in with n8n"
    Then the preset "n8n" is added with "url" set to "https://acme.app.n8n.cloud"
    And the sign-in of "n8n" starts
