# language: en
@E39-4
Feature: Writing an agent with a model's help
  In the editor of a new agent of Settings › Sub-agents, the user describes
  in plain words the agent they want, and the default model of the
  settings writes a draft of it: a name, a description, the tools, a model
  and the instructions. The model is called once, with no tool to call; it
  is told the description, the tools a sub-agent may get (each with its
  description) and the models offered, nothing else.

  The draft is only a proposal: nothing is written to the configuration
  folder until the user saves the agent from the editor, where it is
  checked like any agent of theirs. Before it reaches the editor, a tool
  the assistant does not have or that a sub-agent never gets is dropped, a
  model that is not offered is dropped (the agent then runs on the
  conversation's model) and the name is written in the form of an agent's
  name.

  The drafting call is priced and recorded like any other model call, with
  no conversation: it counts in the costs and against the monthly budget.

  A blank description is refused ("command.invalid_arguments") without
  calling the model; with no default model the draft is refused
  ("model.not_configured"); an answer that is not an agent is refused
  ("subagent.draft_failed").

  Background:
    Given the models offered are:
      | model            | runs   |
      | anthropic/claude | remote |
      | openai/gpt       | remote |
    And a rule "notes.read" at level "auto"
    And a read-only tool "notes.read"
    And a rule "web.search" at level "auto"
    And a read-only tool "web.search" whose output is untrusted
    And a side-effect tool "memory.save"
    And the user has no agents of their own
    And the default model of the settings is "openai/gpt"

  Scenario: the draft keeps only the tools a sub-agent may get and the models offered, and nothing is saved
    Given the drafting model "openai/gpt" answers:
      """json
      {
        "name": "Weekly Digest!",
        "description": "Writes the weekly digest of your notes.",
        "tools": ["notes.read", "memory.save", "calendar.read", "web.search"],
        "model": "mistral/large",
        "prompt": "You are the digest agent. List what changed in the notes this week."
      }
      """
    When the user asks the settings for a draft of the agent described as "An agent that sums up what changed in my notes each week"
    Then the settings propose the agent:
      | name        | weekly-digest                                                       |
      | description | Writes the weekly digest of your notes.                             |
      | tools       | notes.read, web.search                                              |
      | model       |                                                                     |
      | prompt      | You are the digest agent. List what changed in the notes this week. |
    And the agents folder of the configuration folder holds no agent file
    And the settings show the agents:
      | agent    | standard | enabled |
      | research | yes      | yes     |
      | review   | yes      | yes     |
      | summary  | yes      | yes     |

  Scenario: the drafting model is told the description, the tools a sub-agent may get and the models offered, with no tool to call
    Given the drafting model "openai/gpt" answers:
      """json
      {
        "name": "weekly-digest",
        "description": "Writes the weekly digest of your notes.",
        "tools": ["notes.read"],
        "model": "",
        "prompt": "You are the digest agent. List what changed in the notes this week."
      }
      """
    When the user asks the settings for a draft of the agent described as "An agent that sums up what changed in my notes each week"
    Then the drafting model "openai/gpt" was called once, with no tool to call
    And the drafting model "openai/gpt" received the description "An agent that sums up what changed in my notes each week" as the user's message
    And the drafting model "openai/gpt" was told the tools "notes.read, web.search", each with its description, and never "memory.save"
    And the drafting model "openai/gpt" was told the models "anthropic/claude, openai/gpt"
    And the drafting model "anthropic/claude" was never called

  Scenario: the drafting call is priced and recorded with no conversation, in the costs and against the budget
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
      | openai    | gpt    | 1     | 2      |
    And a monthly budget of 10.00 EUR for the delegation
    And each call to "openai/gpt" uses 1000000 input and 500000 output tokens
    And the drafting model "openai/gpt" answers:
      """json
      {
        "name": "weekly-digest",
        "description": "Writes the weekly digest of your notes.",
        "tools": ["notes.read"],
        "model": "",
        "prompt": "You are the digest agent. List what changed in the notes this week."
      }
      """
    When the user asks the settings for a draft of the agent described as "An agent that sums up what changed in my notes each week"
    Then the usage ledger holds, with no conversation:
      | provider | model | calls | input   | output | cost |
      | openai   | gpt   | 1     | 1000000 | 500000 | 2.00 |
    And the costs screen counts 2.00 EUR this month
    And the monthly budget of the delegation is "ok" with 2.00 EUR spent of 10.00 EUR

  Scenario: a blank description is refused without calling the model
    When the user asks the settings for a draft of the agent described as "   "
    Then the settings refuse it with the error code "command.invalid_arguments" and the parameters ""
    And the drafting model "openai/gpt" was never called
    And the agents folder of the configuration folder holds no agent file

  Scenario: with no default model, the draft is refused
    Given the settings have no default model
    When the user asks the settings for a draft of the agent described as "An agent that sums up what changed in my notes each week"
    Then the settings refuse it with the error code "model.not_configured" and the parameters ""
    And the agents folder of the configuration folder holds no agent file

  Scenario: an answer that is not an agent is refused, and nothing is saved
    Given the drafting model "openai/gpt" answers:
      """
      Sure! Here is an agent that sums up your notes: it reads them every Monday.
      """
    When the user asks the settings for a draft of the agent described as "An agent that sums up what changed in my notes each week"
    Then the settings refuse it with the error code "subagent.draft_failed" and the parameters ""
    And the drafting model "openai/gpt" was called once, with no tool to call
    And the agents folder of the configuration folder holds no agent file
