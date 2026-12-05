# language: en
@E8-8
Feature: MCP client
  Kleia connects to the MCP servers the user declares in the settings: a
  local server started as a subprocess (stdio) or a remote one (Streamable
  HTTP). The handshake lists the server's tools; each one is offered to the
  assistant as "<server>.<tool>", the tool name lowercased and every other
  character than a-z, 0-9 and "_" turned into "_", with the server's input
  schema. When two tools of a server end up with the same name, the first in
  the order of their names registers and the other is skipped. Every call
  goes through the Command: arguments checked against the schema, the
  user's rule (no default: "to confirm"), the journal. Nothing
  coming from an MCP server can be verified, so every one of its tools has a
  side effect and an untrusted output, which taints the conversation.
  A failing server shows an error code, loses its tools while it is down and
  is restarted with an exponential backoff (1 s, 2 s, 4 s… up to 60 s); the
  other servers keep working.

  Background:
    Given the MCP server "github" over "stdio" offering:
      | tool          | description         | schema                                                                              |
      | search-issues | Search the issues   | {"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}     |
    And the MCP server "weather" over "http" offering:
      | tool          | description         | schema                                                                              |
      | forecast      | Forecast for a city | {"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}       |

  Scenario: the tools of the servers are registered under their name, with their schema
    When the MCP servers start
    Then the server "github" is "running"
    And the assistant is offered the tool "github.search_issues" with the schema of "search-issues"
    And the assistant is offered the tool "weather.forecast" with the schema of "forecast"

  Scenario Outline: a call asks the user by default and its result taints the conversation (<transport> server)
    Given the MCP servers are running
    When the model calls "<tool>" with <args> and the user approves
    Then the user was asked to validate "<tool>"
    And the server "<server>" received the call "<server tool>" with <args>
    And the model receives "<answer>"
    And the MCP result is untrusted and the conversation is tainted

    Examples:
      | transport | server  | tool                 | server tool   | args              | answer                 |
      | stdio     | github  | github.search_issues | search-issues | {"query":"crash"} | search-issues answered |
      | http      | weather | weather.forecast     | forecast      | {"city":"Lyon"}   | forecast answered      |

  Scenario: a call the user refuses never reaches the server
    Given the MCP servers are running
    When the model calls "github.search_issues" with {"query":"crash"} and the user refuses
    Then the MCP call ends "rejected"
    And the server "github" received no call

  Scenario: arguments that do not match the schema are refused before the server
    Given the MCP servers are running
    When the model calls "github.search_issues" with {"query":3} and the user approves
    Then the MCP call ends "invalid_args"
    And the user was not asked anything
    And the server "github" received no call

  Scenario: a tool the core cannot take is skipped, the other tools register
    Given the MCP server "github" also offers:
      | tool          | description     | schema                                                                                |
      | graph         | Query the graph | {"type":"object","properties":{"q":{"anyOf":[{"type":"string"},{"type":"integer"}]}}} |
      | search.issues | Same name again | {"type":"object","properties":{}}                                                     |
    When the MCP servers start
    Then the assistant is offered the tool "github.search_issues" with the schema of "search-issues"
    And the assistant is not offered the tool "github.graph"
    And the server "github" skipped its tool "graph" with "mcp.invalid_schema"
    And the server "github" skipped its tool "search.issues" with "mcp.name_collision"

  Scenario: a change of the server's tool list updates the registry
    Given the MCP servers are running
    When the server "github" adds the tool "close-issue" and removes "search-issues"
    Then the assistant is offered the tool "github.close_issue" with the schema of "close-issue"
    And the assistant is not offered the tool "github.search_issues"

  Scenario: a crashed server loses its tools and shows its code, the others keep working
    Given the MCP servers are running
    When the server "github" crashes
    Then the server "github" is "crashed" with "mcp.crashed"
    And the assistant is not offered the tool "github.search_issues"
    And a call to "weather.forecast" with {"city":"Lyon"} still answers "forecast answered"

  Scenario: a crashed server is restarted with an exponential backoff
    Given the MCP servers are running
    And the server "github" crashed and its next start fails
    When the restart delays elapse
    Then the server "github" was restarted after waiting "1s, 2s"
    And the server "github" is "running"
    And the assistant is offered the tool "github.search_issues" with the schema of "search-issues"

  Scenario Outline: a server that cannot start shows its code, the others keep working (<failure>)
    Given the server "github" fails at the <failure>
    When the MCP servers start
    Then the server "github" is "failed" with "<code>"
    And the assistant is not offered the tool "github.search_issues"
    And the server "weather" is "running"

    Examples:
      | failure   | code                 |
      | start     | mcp.start_failed     |
      | handshake | mcp.handshake_failed |

  Scenario: a call that outlasts the time limit is cancelled on the server
    Given the calls are limited to 200 milliseconds
    And the tool "forecast" of "weather" waits until it is cancelled
    And the MCP servers are running
    When the model calls "weather.forecast" with {"city":"Lyon"} and the user approves
    Then the MCP call ends "timeout"
    And the server "weather" saw the call cancelled

  Scenario: the user stopping the conversation cancels the call on the server
    Given the tool "forecast" of "weather" waits until it is cancelled
    And the MCP servers are running
    When the user stops the conversation while "weather.forecast" runs
    Then the server "weather" saw the call cancelled

  Scenario: secret headers and variables go to the keychain, never to the settings file
    When the user saves the server "linear" over "http" at "https://mcp.linear.app/mcp" with:
      | kind   | name          | value          | secret |
      | header | Authorization | Bearer tok-123 | yes    |
      | header | X-Team        | core           | no     |
    Then the settings file does not contain "tok-123"
    And the keychain holds "Bearer tok-123" under the reference "mcp/linear/header/authorization"
    And the server "linear" is started with the header "Authorization" set to "Bearer tok-123"

  Scenario: disabling a server in the settings stops it alone
    Given the MCP servers are running from the settings
    When the user disables the server "weather" in the settings
    Then the server "weather" is "disabled"
    And the assistant is not offered the tool "weather.forecast"
    And the server "github" was started once

  @F16-2
  Scenario Outline: a server cannot take the id of a built-in module (<id>)
    The id of a server prefixes its tools. A server named after a built-in
    module, whether the module is on or off, would own that module's tool
    names and their automatic default levels (ADR 0099, audit K-13).
    When the user saves the local server "<id>" running "npx"
    Then the server is refused with "mcp.reserved_id" for the id "<id>"
    And the settings hold no server "<id>"

    Examples:
      | id     |
      | gh     |
      | pandoc |
      | bash   |
      | email  |
      | files  |
      | local  |
      | core   |
