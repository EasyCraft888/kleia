# language: en
@E39-4
Feature: Writing an agent with a model's help in Settings › Sub-agents
  In the editor of a new agent, "Write with help" opens a dialog where the
  user describes the agent in plain words; "Draft" asks the backend for a
  draft and fills the editor with it: the name, the description, the
  tools, the model and the instructions. The draft is not saved: the user
  reviews it, changes it if they like, and saves it with "Save the agent"
  like any agent of theirs. While the draft is being written, the dialog
  shows it is busy; a refused draft shows its message from its error code;
  "Cancel" closes the dialog and leaves the editor as it was.

  Background:
    Given the catalog's agents in the settings:
      | agent    | description                                                     | standard | enabled |
      | research | Searches the web and your notes, then reports sourced findings. | yes      | yes     |
    And the tools a sub-agent may get:
      | tool       | description              |
      | notes.read | Reads one of your notes. |
      | web.search | Searches the web.        |
    And the models offered are "anthropic/claude, openai/gpt"

  Scenario: a draft written with help fills the editor, and nothing is saved
    Given the backend drafts the agent:
      | name          | description                             | tools                  | model      | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read, web.search | openai/gpt | You are the digest agent. List what changed in the notes this week. |
    When I draft with help, in a new agent of the section "Sub-agents", the agent described as "An agent that sums up what changed in my notes each week"
    Then the backend is asked for a draft of "An agent that sums up what changed in my notes each week"
    And the editor holds the agent:
      | name          | description                             | tools                  | model      | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read, web.search | openai/gpt | You are the digest agent. List what changed in the notes this week. |
    And no agent is saved yet

  Scenario: the draft, reviewed by the user, is saved only by "Save the agent"
    Given the backend drafts the agent:
      | name          | description                             | tools      | model | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read |       | You are the digest agent. List what changed in the notes this week. |
    And I drafted with help, in a new agent of the section "Sub-agents", the agent described as "An agent that sums up what changed in my notes each week"
    And I changed the description in the editor to "Writes the digest of your notes for Monday morning."
    When I click "Save the agent"
    Then the new agent is saved as:
      | name          | description                                         | tools      | model | prompt                                                              |
      | weekly-digest | Writes the digest of your notes for Monday morning. | notes.read |       | You are the digest agent. List what changed in the notes this week. |

  Scenario: while the draft is being written, the dialog shows it is busy
    Given the backend is still writing the draft
    When I draft with help, in a new agent of the section "Sub-agents", the agent described as "An agent that sums up what changed in my notes each week"
    Then the dialog "Write with help" shows the button "Drafting…", disabled
    And no agent is saved yet

  Scenario: a refused draft shows its message from the error code
    Given the backend refuses to draft with the code "model.not_configured"
    When I draft with help, in a new agent of the section "Sub-agents", the agent described as "An agent that sums up what changed in my notes each week"
    Then the error "No model is configured. Add a provider in the settings." is shown
    And no agent is saved yet

  Scenario: Cancel closes the dialog and leaves the editor as it was
    Given I typed the name "my-digest" in a new agent of the section "Sub-agents"
    When I describe with help the agent as "An agent that sums up what changed in my notes each week", then cancel
    Then the backend is not asked for a draft
    And the editor holds the agent:
      | name      | description | tools | model | prompt |
      | my-digest |             |       |       |        |
