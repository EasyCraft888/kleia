# language: en
@E18-8
Feature: Invoke a skill from the composer
  Typing "/" at the start of the composer lists the enabled skills,
  filtered as the user types and selectable with the keyboard. The chosen
  skill shows as a chip and is sent with the message, so it is loaded
  without the model having to decide. A disabled skill is never offered,
  and an unknown "/name" is sent as plain text.

  Background:
    Given the enabled skills are "weekly-review, email-drafts, weekly-planning"

  Scenario: "/" lists the enabled skills, filtered as the user types
    When the user types "/week" in the composer
    Then the skill menu offers "weekly-review, weekly-planning"

  Scenario: choose a skill with the keyboard and send
    When the user types "/week" in the composer
    And the user presses "ArrowDown" then "Enter"
    Then the composer shows the chip "Skill weekly-planning"
    When the user writes "Plan my week" and sends it
    Then the message "Plan my week" is sent with the skill "weekly-planning"
    And the composer shows no chip

  Scenario: a disabled skill is never offered
    When the user types "/travel" in the composer
    Then no skill menu is shown

  Scenario: an unknown "/name" is sent as plain text
    When the user types "/travel to Lyon" in the composer
    And the user presses "Enter"
    Then the message "/travel to Lyon" is sent without a skill

  Scenario: the chip can be removed
    When the user types "/email" in the composer
    And the user presses "Enter"
    And the user clicks "Remove the skill email-drafts"
    And the user writes "Hello" and sends it
    Then the message "Hello" is sent without a skill
