# language: en
@E30-3
Feature: "This project" in the permission dialog
  In a conversation of a project, a permission request may be granted for
  the project (ADR 0082): every conversation of the project gets it. Within
  the project's rules, the dialog offers once, this conversation and this
  project; above them, once and this project only, as the project is the
  only saved scope above its ceiling. Outside a project, "this project" is
  never shown.

  Scenario: a request within the project's rules may be granted for this project
    Given a pending request for "files.write" at "auto" in a project conversation, offered "once, conversation, project"
    When I choose "For this project" and click "Grant"
    Then the request is answered "approved" for the scope "project"
    And the dialog said "For this project" applies to every conversation of the project

  Scenario: above the project's rules, only "this project" saves it
    Given a pending request for "files.write" at "auto" above the project's rules, offered "once, project"
    Then "For this conversation" cannot be chosen
    And "For this project" can be chosen

  Scenario: outside a project there is no "this project"
    Given a pending request for "files.write" at "auto" in a conversation of no project, offered "once, conversation"
    Then there is no "For this project" choice

  Scenario: in a contaminated project conversation, "always" may be saved in the project
    Given a pending request for "files.write" at "auto" in a contaminated project conversation
    When I choose "Yes, always, even in contaminated conversations"
    And I choose "This project" and click "Grant"
    Then the request is answered "approved", even in contaminated conversations, for "project"
