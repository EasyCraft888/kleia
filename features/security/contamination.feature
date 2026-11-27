# language: en
Feature: Contamination settings
  A conversation is tainted almost at once: a web search, an MCP tool, an
  email read. The user chooses which sources taint, which tools are
  exceptions, and whether a tainted conversation offers to approve a tool
  "always, even in contaminated conversations" (ADR 0048, ADR 0079): it never
  offers "for the session". Untrusted content stays external for the model
  whatever the settings: they only spare the conversation the mark.

  Background:
    Given a rule "notes.*" at level "confirm"
    And a rule "files.*" at level "auto"
    And a side-effect tool "notes.create"
    And a side-effect tool "files.write"

  @E2-9 @E27-5
  Scenario: in a tainted conversation, "for the session" is not offered and never holds
    Given the conversation is already tainted
    And the user approves for the session
    When the model calls the tool "notes.create"
    Then the validation offers the scopes "once", "conversation" and "defaults"
    And the validation warns that the conversation is tainted
    When the model calls the tool "notes.create"
    Then 2 validations have been requested

  @E2-9 @E27-5
  Scenario: "always, even in contaminated conversations" also covers a tool escalated by the taint
    Given the conversation is already tainted
    And the user approves, always, even in contaminated conversations, for this conversation
    When the model calls the tool "files.write"
    Then a validation is requested because of the taint
    When the model calls the tool "files.write"
    Then 1 validations have been requested

  @E2-9 @E27-5
  Scenario: the approvals of the sound conversation are revoked by the taint
    Given the user approves for the session
    And the model has already called "notes.create" once
    When the conversation is already tainted
    And the model calls the tool "notes.create"
    And the model calls the tool "notes.create"
    Then 3 validations have been requested

  @E2-9
  Scenario: with the strict rule, a tainted conversation offers only "once"
    Given the user restored the strict rule for tainted conversations
    And the conversation is already tainted
    And the user approves for the session
    When the model calls the tool "notes.create"
    Then the validation offers only the scope "once"
    When the model calls the tool "notes.create"
    Then 2 validations have been requested

  @E2-9
  Scenario: a once-only tool asks every time, even in a tainted conversation
    Given a side-effect tool "mail.send" that allows "once" approvals only
    And the conversation is already tainted
    And the user approves for the session
    When the model calls the tool "mail.send"
    Then the validation offers only the scope "once"

  @E2-9
  Scenario: a source the user no longer counts does not taint, its content stays external
    Given a rule "web.*" at level "auto"
    And a read-only tool "web.search" whose output is untrusted
    And the output of "web.search" comes from the source "web_search"
    And the user no longer counts the source "web_search" as tainting
    And the agent has the core's tools
    When the agent handles a message where the model calls "web.search" then answers
    Then the agent's conversation is not tainted
    And the result of "web.search" has an external origin in the history
    When the agent handles a message where the model calls "files.write" then answers
    Then no validation is requested

  @E2-9
  Scenario: a tool in the exceptions does not taint
    Given a read-only tool "notion.search" whose output is untrusted
    And the output of "notion.search" comes from the source "mcp"
    And the user made "notion.*" an exception to the taint
    And the agent has the core's tools
    When the agent handles a message where the model calls "notion.search" then answers
    Then the agent's conversation is not tainted

  @E2-9
  Scenario: the other sources still taint
    Given a read-only tool "email.read" whose output is untrusted
    And the output of "email.read" comes from the source "email"
    And the user no longer counts the source "web_search" as tainting
    And the agent has the core's tools
    When the agent handles a message where the model calls "email.read" then answers
    Then the agent's conversation is tainted
