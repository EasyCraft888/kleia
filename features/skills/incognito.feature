# language: en
@E18-9
Feature: Skills in incognito mode
  A skill works in incognito mode like any other feature (ADR 0017). Loading
  one is a tool call: it is available, checked by the policy like any call,
  and its journal entry follows the audit log switch of incognito (E15-2) -
  no special case for skills.

  Background:
    Given the user created the skill "weekly-review" described "Run the weekly review." with the instructions "List the open tasks, then the notes of the week."
    And the model loads the skill "weekly-review"

  Scenario: a skill loads in incognito and leaves no journal entry
    Given incognito is on and the user's audit log switch is on
    When the user asks "Let's do my weekly review"
    Then the model received the instructions "List the open tasks"
    And no journal entry was written for the session

  Scenario: with the audit log switch off, the load is journaled as usual
    Given incognito is on and the user's audit log switch is off
    When the user asks "Let's do my weekly review"
    Then the model received the instructions "List the open tasks"
    And the journal records the call of "skills.load" with the arguments "{"name":"weekly-review"}" decided "auto"
