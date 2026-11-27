# language: en
@E2-9
Feature: Contamination settings
  The Contamination section says what taints a conversation: one switch per
  source, the tools that never taint, and whether a tainted conversation
  offers to approve a tool "always, even in contaminated conversations"
  (ADR 0048, ADR 0079). A change is saved at once.

  Background:
    Given every source taints, no tool is an exception and session approvals are allowed

  Scenario: every source has its switch, on by default
    When I open the section "Contamination"
    Then the switches "Web search", "MCP servers" and "Offer “Yes, always” in a tainted conversation" are on

  Scenario: turning a source off saves it
    When I open the section "Contamination"
    And I turn off the switch "Web search"
    Then the contamination settings are saved with "web_search" off
    And the switch "Web search" is off

  Scenario: a tool pattern is added to the exceptions
    When I open the section "Contamination"
    And I add the exception "notion.*"
    Then the contamination settings are saved with the exceptions "notion.*"
    And the exception "notion.*" is listed

  Scenario: the strict rule is restored
    When I open the section "Contamination"
    And I turn off the switch "Offer “Yes, always” in a tainted conversation"
    Then the contamination settings are saved without session approvals
