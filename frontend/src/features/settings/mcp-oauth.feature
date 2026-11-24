# language: en
@E32-2
Feature: Signing in to an MCP server from the settings
  A remote MCP server may sign in with OAuth (ADR 0044). In the form, the
  user picks "OAuth sign-in" instead of headers and may give the client ID
  of their own app, with its secret (masked) and the redirect URI to
  register; without one, Kleia registers itself. Once added, the sign-in
  starts. A server waiting for a sign-in offers "Sign in"; while the browser
  is open the user can cancel; a signed-in server offers "Sign out".

  Background:
    Given the MCP servers:
      | id     | name   | state            | signed in | error               |
      | notion | Notion | sign_in_required | no        | mcp.sign_in_required |
      | linear | Linear | running          | yes       |                     |

  Scenario: add a remote server that signs in with OAuth
    When I fill the form of the remote server "atlassian" at "https://mcp.atlassian.com/v1/mcp" with the OAuth sign-in
    Then the form shows "Client ID (optional)" and no client secret
    When I click "Add the server"
    Then the server "atlassian" is added with OAuth and the client "" and the secret ""
    And the sign-in of "atlassian" starts

  Scenario: add a remote server with the user's own OAuth client
    When I fill the form of the remote server "slack" at "https://mcp.slack.com/mcp" with the OAuth sign-in
    And I type the client ID "123.456" and the client secret "shh"
    Then the client secret is masked
    And the form shows "Redirect URI to register for this app: http://127.0.0.1:53134"
    When I click "Add the server"
    Then the server "slack" is added with OAuth and the client "123.456" and the secret "shh"

  Scenario: a server waiting for a sign-in is signed in from its card
    When I open the section "MCP servers"
    Then the server "Notion" shows "Sign-in required" and "The server “notion” needs you to sign in."
    When I click "Sign in to Notion"
    Then the server "Notion" shows "Finish signing in in your browser…"
    And the sign-in of "notion" starts
    When the user consents in the browser
    Then the server "Notion" no longer shows "Finish signing in in your browser…"

  Scenario: the user cancels a sign-in in progress
    When I open the section "MCP servers"
    And I click "Sign in to Notion"
    And I cancel the sign-in
    Then the sign-in of "notion" is cancelled
    And no error is shown

  Scenario: a refused sign-in is explained
    Given the sign-in will be refused with "mcp.sign_in_denied"
    When I open the section "MCP servers"
    And I click "Sign in to Notion"
    Then the section shows "The access to “notion” was refused."

  Scenario: sign out of a signed-in server
    When I open the section "MCP servers"
    Then the server "Linear" shows "Signed in"
    When I click "Sign out of Linear"
    Then the server "linear" is signed out
