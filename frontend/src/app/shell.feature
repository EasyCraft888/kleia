# language: en
@E7-1
Feature: Application shell
  The window is split into a sidebar, the conversation and a resizable right
  panel that never covers the conversation.

  Scenario: the shell shows the sidebar, the conversation and the side panel
    Given the application has started
    Then the sidebar is shown
    And the conversation area is shown
    And the side panel shows the help

  Scenario: the side panel closes and reopens from the conversation header
    Given the application has started
    When I close the side panel
    Then no side panel is shown
    When I reopen it with the "Side panel" button
    Then the side panel shows the help

  Scenario: a module opens in the side panel
    Given the application has started
    When I open the module "Tasks" from the sidebar
    Then the side panel is titled "Tasks"
    And "Tasks" is the current item of the sidebar

  Scenario: the whole shell is usable from the keyboard
    Given the application has started
    When I move the focus with Tab until "Close panel"
    And I press Enter
    Then no side panel is shown
    And the "Side panel" button can be reached with Tab

  Scenario: the theme follows the system
    Given the system uses the dark theme
    When the application has started
    Then the dark theme is applied

  Scenario: the bell announces the pending validations
    Given 2 validations are pending
    When the sidebar is shown in "en"
    Then the bell is labelled "Notifications, 2 validations pending"

  Scenario Outline: the shell text comes from the locales
    Given the application has started in "<locale>"
    Then the sidebar shows "<new>" and "<settings>"

    Examples:
      | locale | new                   | settings |
      | en     | New conversation      | Settings |
      | fr     | Nouvelle conversation | Réglages |

  @E7-11
  Scenario: the sidebar shows the cost of the current month
    Given the backend says the current month is November 2026 and cost 12.40 EUR
    When the application has started in "en"
    Then the sidebar item "Costs" shows "€12.40 · Nov"

  @E7-11
  Scenario: the month cost of the sidebar follows the locale
    Given the backend says the current month is November 2026 and cost 12.40 EUR
    When the application has started in "fr"
    Then the sidebar item "Coûts" shows "12,40 € · nov."

  @E7-11
  Scenario: the costs open in the side panel
    Given the backend says the current month is November 2026 and cost 12.40 EUR
    And the application has started
    When I open "Costs" from the sidebar
    Then the side panel "Costs" shows "November 2026"

  @E9-5
  Scenario: the Web search module opens the search history in the side panel
    Given Kleia's web search history holds the search "hotels lyon" of the conversation "Trip to Lyon"
    And the application has started
    When I open the module "Web search" from the sidebar
    Then the side panel "Web search" lists the search "hotels lyon" of the conversation "Trip to Lyon"
