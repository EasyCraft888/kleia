# language: en
Feature: Taint rule
  External content (email, web page, result of an untrusted tool) can
  contain a prompt injection. As soon as a conversation contains some, it is
  tainted for good: no side effect is triggered in it any more without the
  user's confirmation. A tainted conversation offers "yes, this time" and
  "yes, always, even in contaminated conversations", behind a warning; the
  approvals given before the taint never cross it (ADR 0048, ADR 0079).

  Background:
    Given a rule "files.*" at level "auto"
    And a rule "email.*" at level "auto"
    And a read-only tool "files.read"
    And a side-effect tool "files.write"
    And a read-only tool "email.read" whose output is untrusted

  @E2-5
  Scenario: an automatic tool with side effects goes back to "confirm"
    Given the conversation is already tainted
    And the user approves
    When the model calls the tool "files.write"
    Then a validation is requested because of the taint
    And the validation offers the scopes "once", "conversation" and "defaults"
    And the validation warns that the conversation is tainted
    And the call ends with "succeeded"

  @E2-5
  Scenario: a read-only tool stays automatic
    Given the conversation is already tainted
    When the model calls the tool "files.read"
    Then no validation is requested
    And the call ends with "succeeded"

  @E2-5
  Scenario: without taint, the user's rule applies
    When the model calls the tool "files.write"
    Then no validation is requested
    And the call ends with "succeeded"

  @E2-5
  Scenario: outside taint, the scopes "once" and "session" are offered
    Given a rule "notes.*" at level "confirm"
    And a side-effect tool "notes.create"
    And the user approves
    When the model calls the tool "notes.create"
    Then a validation is requested because of the configuration
    And the validation offers the scopes "once" and "session"
    And the validation does not warn that the conversation is tainted

  @E2-5 @E2-9
  Scenario: an approval "for the session" no longer holds once the conversation is tainted
    Given a rule "notes.*" at level "confirm"
    And a side-effect tool "notes.create"
    And the user approves for the session
    And the model has already called "notes.create" once
    When the conversation is already tainted
    And the model calls the tool "notes.create"
    Then 2 validations have been requested
    And the validation warns that the conversation is tainted

  @E2-6 @E3-5
  Scenario: the output of an untrusted tool is marked by the Command
    When the model calls the tool "email.read"
    Then the call ends with "succeeded"
    And the result is marked untrusted

  @E3-5
  Scenario: an untrusted result taints the conversation for good
    Given the agent has the core's tools
    And the user approves
    When the agent handles a message where the model calls "email.read" then answers
    Then the agent's conversation is tainted
    And the result of "email.read" has an external origin in the history
    When the agent handles a message where the model calls "files.write" then answers
    Then a validation is requested because of the taint
    And the agent's conversation is tainted

  @E3-5
  Scenario: a reopened conversation stays tainted
    Given the agent has the core's tools
    And a tainted conversation reopened from storage
    And the user approves
    When the agent handles a message where the model calls "files.write" then answers
    Then a validation is requested because of the taint
