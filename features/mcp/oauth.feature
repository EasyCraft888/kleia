# language: en
@E32-1
Feature: Signing in to a remote MCP server with OAuth
  A remote MCP server may only accept an OAuth sign-in (ADR 0044). The user
  signs in from the settings: the consent page opens in the browser, Kleia
  registers itself with the server, or uses the user's own client, and keeps
  the session in the keychain, never in the settings file. A server without
  a valid session waits for a sign-in: it never opens a browser by itself.

  Background:
    Given a remote MCP server "notes" that signs in with OAuth and offers the tool "search"

  Scenario: an OAuth server waits for a sign-in, without opening a browser
    When the user adds the OAuth server "notes"
    Then the server "notes" waits for a sign-in
    And no consent page was opened

  Scenario: signing in registers Kleia and keeps the session in the keychain
    Given the user added the OAuth server "notes"
    When the user signs in to "notes" and consents
    Then the server "notes" is "running"
    And the tool "notes.search" is offered
    And Kleia registered itself with the authorization server
    And the keychain holds a session for "notes"
    And the settings file holds no token

  Scenario: a new launch starts signed in, without a browser
    Given the user signed in to "notes"
    When Kleia starts again with its MCP servers
    Then the server "notes" is "running"
    And 1 consent page was opened

  Scenario: a rotated refresh token is written back
    Given the authorization server hands out tokens that expire at once
    And the user signed in to "notes"
    When Kleia starts again with its MCP servers
    Then the server "notes" is "running"
    And the keychain holds a newer session for "notes"

  Scenario: a revoked session waits for a sign-in again
    Given the user signed in to "notes"
    And the authorization server revoked every token
    When Kleia starts again with its MCP servers
    Then the server "notes" waits for a sign-in
    And 1 consent page was opened

  Scenario: the user's own client signs in where Kleia cannot register
    Given the authorization server allows no registration
    And the user added the OAuth server "notes" with the client "user-app" and the secret "app-secret"
    When the user signs in to "notes" and consents
    Then the server "notes" is "running"
    And Kleia did not register itself
    And the token request carried the client secret "app-secret"
    And the keychain holds "app-secret" under the reference "mcp/notes/oauth/clientsecret"

  @E8-11
  Scenario: Kleia's own client signs in where Kleia cannot register
    A server that lets no client register itself (GitHub) signs in with
    the OAuth app Kleia ships for its address (ADR 0049).
    Given the authorization server allows no registration
    And Kleia has its own client "kleia-app" with the secret "kleia-secret" for that server
    And the user added the OAuth server "notes"
    When the user signs in to "notes" and consents
    Then the server "notes" is "running"
    And Kleia did not register itself
    And the token request carried the client secret "kleia-secret"
    And the keychain holds no client secret for "notes"

  @E8-11
  Scenario: Kleia's own client goes only to the address it was made for
    A server at another address never gets Kleia's client, whatever its id.
    Given the authorization server allows no registration
    And Kleia has its own client "kleia-app" with the secret "kleia-secret" for another address
    And the user added the OAuth server "notes"
    When the user signs in to "notes" and consents
    Then the sign-in is refused with "mcp.oauth_unsupported"

  Scenario: a server that allows no registration needs the user's client
    Given the authorization server allows no registration
    And the user added the OAuth server "notes"
    When the user signs in to "notes" and consents
    Then the sign-in is refused with "mcp.oauth_unsupported"
    And no consent page was opened

  Scenario: the user refuses the access
    Given the user added the OAuth server "notes"
    When the user signs in to "notes" and refuses
    Then the sign-in is refused with "mcp.sign_in_denied"
    And the server "notes" waits for a sign-in

  Scenario: the user never answers
    Given the user added the OAuth server "notes"
    When the user signs in to "notes" and never answers
    Then the sign-in is refused with "mcp.sign_in_timeout"

  Scenario: the user cancels a sign-in in progress
    Given the user added the OAuth server "notes"
    When the user starts signing in to "notes" then cancels
    Then the sign-in is refused with "mcp.sign_in_cancelled"

  Scenario: signing out removes the session
    Given the user signed in to "notes"
    When the user signs out of "notes"
    Then the server "notes" waits for a sign-in
    And the keychain holds nothing for "notes"

  Scenario: removing an OAuth server removes its keychain entries
    Given the user signed in to "notes"
    When the user removes the server "notes" in the settings
    Then the keychain holds nothing for "notes"

  Scenario Outline: OAuth is refused <case>
    When the user saves the OAuth server "x" over "<transport>" with the header "<header>"
    Then the server is refused with "mcp.invalid_server" on "auth"

    Examples:
      | case                         | transport | header        |
      | for a local server           | stdio     | X-Org         |
      | beside an Authorization header | http    | Authorization |
