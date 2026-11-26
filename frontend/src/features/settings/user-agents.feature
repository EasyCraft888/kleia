# language: en
@E39-3
Feature: The user's own agents in Settings › Sub-agents
  In Settings › Sub-agents, the user writes their own agents next to the
  standard ones: "New agent" opens an editor with the name, the
  description, the tools (only the ones a sub-agent may get, each with its
  description), the model (an offered one, or the conversation's model)
  and the instructions. The user's agents are listed in the same list as
  the standard ones, marked "Yours", each with its switch, Edit and Delete;
  Delete asks for a confirmation inside the application. An agent file
  Kleia cannot read shows its message from its error code, with Edit and
  Delete. A refused save shows its message from its error code. Standard
  agents can only be switched.

  Background:
    Given the catalog's agents in the settings:
      | agent    | description                                                     | standard | enabled |
      | research | Searches the web and your notes, then reports sourced findings. | yes      | yes     |
    And the tools a sub-agent may get:
      | tool       | description              |
      | notes.read | Reads one of your notes. |
      | web.search | Searches the web.        |
    And the models offered are "anthropic/claude, openai/gpt"

  Scenario: a new agent written in the editor is saved and listed as the user's
    When I create in the section "Sub-agents" the agent:
      | name          | description                             | tools      | model      | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read | openai/gpt | You are the digest agent. List what changed in the notes this week. |
    Then the new agent is saved as:
      | name          | description                             | tools      | model      | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read | openai/gpt | You are the digest agent. List what changed in the notes this week. |
    And the list "Agents" shows the agent "weekly-digest" marked "Yours", its switch on

  Scenario: the editor offers only the tools a sub-agent may get, and the conversation's model first
    When I open a new agent in the section "Sub-agents"
    Then the editor offers the tools:
      | tool       | description              |
      | notes.read | Reads one of your notes. |
      | web.search | Searches the web.        |
    And the editor offers the models "The conversation's model, anthropic/claude, openai/gpt", "The conversation's model" chosen

  Scenario: the user edits their agent from its row
    Given the user's agent in the settings:
      | name          | description                             | tools      | model      | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read | openai/gpt | You are the digest agent. List what changed in the notes this week. |
    When I change the description of the agent "weekly-digest" to "Writes the digest of your notes for Monday morning."
    Then the agent "weekly-digest" is saved as:
      | name          | description                                         | tools      | model      | prompt                                                              |
      | weekly-digest | Writes the digest of your notes for Monday morning. | notes.read | openai/gpt | You are the digest agent. List what changed in the notes this week. |

  Scenario: deleting an agent asks for a confirmation inside the application first
    Given the user's agent in the settings:
      | name          | description                             | tools      | model | prompt                                                              |
      | weekly-digest | Writes the weekly digest of your notes. | notes.read |       | You are the digest agent. List what changed in the notes this week. |
    When I open the section "Sub-agents"
    And I click "Delete the agent weekly-digest"
    Then a confirmation inside the application names "weekly-digest"
    And no agent is deleted yet
    When I confirm with "Delete"
    Then the agent "weekly-digest" is deleted

  Scenario: an agent file in error shows its message; a standard agent can only be switched
    Given the user's agent file "broken" in error with the code "agent_profile.missing_description"
    When I open the section "Sub-agents"
    Then the row "broken" shows "The agent profile has no description." with the buttons "Edit the agent broken" and "Delete the agent broken"
    And the row "research" has its switch and no button to edit or delete it

  Scenario: a save the backend refuses shows its message from the error code
    Given the backend refuses to create the agent "research" with the code "agent_profile.duplicate_name"
    When I create in the section "Sub-agents" the agent:
      | name     | description            | tools      | model | prompt                               |
      | research | My own research agent. | web.search |       | You are my research agent. Be brief. |
    Then the error "An agent named “research” already exists." is shown
