# language: en
@E8-5
Feature: Tasks view
  The tasks are shown with checkboxes, due dates and priorities, in the side
  panel opened from the sidebar and in the results of the tasks tools in
  the thread. Ticking a box, adding or deleting a task acts on the task file
  at once, without the assistant. Every view follows the changes, whoever
  makes them: the user, from any view, or the assistant. Today is
  November 21, 2026.

  Background:
    Given my tasks are:
      | id | title              | done | due        | priority |
      | t1 | Call the notary    | no   | 2026-11-20 | high     |
      | t2 | Send the invoices  | no   | 2026-11-21 | normal   |
      | t3 | Buy stamps         | no   |            | low      |
      | t4 | Renew the passport | yes  |            | normal   |

  Scenario: the tasks panel opens from the sidebar with the open tasks
    When I open "Tasks" in the sidebar
    Then the side panel "Tasks" lists "Call the notary", "Send the invoices" and "Buy stamps"
    And "Renew the passport" is not listed

  Scenario: the done tasks are shown on demand
    Given the side panel "Tasks" is open
    When I choose to show the done tasks
    Then "Renew the passport" is listed, ticked

  Scenario: due dates and priorities are shown
    When I open "Tasks" in the sidebar
    Then "Call the notary" is shown overdue, due "Nov 20, 2026", with the priority "High"
    And "Send the invoices" is shown due "Today"
    And "Buy stamps" shows the priority "Low"

  Scenario: ticking a task completes it
    Given the side panel "Tasks" is open
    When I tick "Call the notary"
    Then the task "t1" is marked done
    And "Call the notary" is no longer listed

  Scenario: unticking a done task reopens it
    Given the side panel "Tasks" is open, showing the done tasks
    When I untick "Renew the passport"
    Then the task "t4" is reopened
    And "Renew the passport" is listed, not ticked

  Scenario: quick add with a due date and a priority
    Given the side panel "Tasks" is open
    When I quickly add "Water the plants" due "2026-11-25" with the priority "High"
    Then the task "Water the plants" is added due "2026-11-25" with the priority "high"
    And "Water the plants" is listed

  Scenario: deleting a task
    Given the side panel "Tasks" is open
    When I delete "Buy stamps"
    Then the task "t3" is deleted
    And "Buy stamps" is no longer listed

  Scenario: a refused action shows its translated message
    Given the side panel "Tasks" is open
    And the task "t1" no longer exists in the task file
    When I tick "Call the notary"
    Then the side panel "Tasks" shows the error "This task no longer exists."

  Scenario: a list of the assistant shows the tasks in the thread
    Given a conversation where the assistant listed "t1" and "t3"
    When I open the conversation
    Then the thread lists "Call the notary" and "Buy stamps"
    And "Send the invoices" is not listed in the thread

  Scenario: ticking a task in the thread completes it
    Given a conversation where the assistant listed "t1" and "t3"
    And the conversation is open
    When I tick "Buy stamps" in the thread
    Then the task "t3" is marked done
    And "Buy stamps" is ticked in the thread

  Scenario: an action of the assistant refreshes every view
    Given a conversation where the assistant listed "t1" and "t3"
    And the conversation is open
    And the side panel "Tasks" is open
    When the assistant completes "t1"
    Then "Call the notary" is ticked in the thread
    And "Call the notary" is no longer listed

  Scenario: a deletion of the assistant is a compact line in the thread
    Given a conversation where the assistant deleted "t9"
    When I open the conversation
    Then the thread says "Task deleted"

  Scenario: a result without usable data keeps the text of the tool block
    Given a conversation where the list of the assistant returned unreadable data and the text "t1 [ ] Call the notary"
    When I open the conversation
    And I expand the block "tasks.list"
    Then the result "t1 [ ] Call the notary" is shown as text
