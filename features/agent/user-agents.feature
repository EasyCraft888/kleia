# language: en
@E39-3
Feature: The user's own agents
  Besides the standard agents Kleia ships, the user writes their own agents
  in Settings › Sub-agents: a name, a description, the tools it uses, a
  model it prefers (or the conversation's model) and its instructions. Each
  one is a file of its own on this computer, "<name>.md" in the "agents"
  folder of the configuration folder, in the format of a standard agent,
  readable by the user alone. The file name is the agent's name.

  A user agent is checked like a standard one. Saving refuses a name already
  taken, a standard agent's included ("agent_profile.duplicate_name"), a
  tool a sub-agent never gets ("agent_profile.forbidden_tool") and a tool the
  assistant does not have ("agent_profile.unknown_tool"): nothing is
  written. A file the settings cannot read as an agent is listed with its
  error code and never offered to the assistant; a tool of a module turned
  off since does not make it invalid, it is only left out of the
  delegation, as for a standard agent.

  A user agent is on until the user turns it off, is switched like a
  standard one, and the assistant starts it the same way, by name with
  "core.delegate" and its "agent" argument. A file changed outside Kleia is
  read from the next message. Deleting a user agent removes its file and its
  switch.

  Background:
    Given the models offered are:
      | model            | runs   |
      | anthropic/claude | remote |
      | openai/gpt       | remote |
    And a rule "notes.read" at level "auto"
    And a read-only tool "notes.read"
    And the tool "notes.read" responds "Note A: budget 2027 is 40k"
    And a rule "web.search" at level "auto"
    And a read-only tool "web.search" whose output is untrusted
    And a side-effect tool "memory.save"

  Scenario: a user creates an agent in the settings: it is saved in the configuration folder, listed as theirs and on
    Given the user has no agents of their own
    When the user creates in the settings the agent:
      | name        | weekly-digest                                                       |
      | description | Writes the weekly digest of your notes.                             |
      | tools       | notes.read, web.search                                              |
      | model       | openai/gpt                                                          |
      | prompt      | You are the digest agent. List what changed in the notes this week. |
    Then the settings show the agents:
      | agent         | standard | enabled |
      | research      | yes      | yes     |
      | review        | yes      | yes     |
      | summary       | yes      | yes     |
      | weekly-digest | no       | yes     |
    And the agents folder of the configuration folder holds only "weekly-digest.md", readable by the user alone
    And the agent file "weekly-digest.md" reads as the agent:
      | name        | weekly-digest                                                       |
      | description | Writes the weekly digest of your notes.                             |
      | tools       | notes.read, web.search                                              |
      | model       | openai/gpt                                                          |
      | prompt      | You are the digest agent. List what changed in the notes this week. |
    And the configuration file has no Sub-agents section
    And the settings offer an agent only the tools "notes.read, web.search", each with its description

  Scenario: a user edits and renames their agent: its file follows the new name
    Given the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read, web.search]
      model: openai/gpt
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    When the user edits in the settings the agent "weekly-digest" into:
      | name        | monday-digest                                                |
      | description | Writes the digest of your notes for Monday morning.          |
      | tools       | notes.read                                                   |
      | model       |                                                              |
      | prompt      | You are the digest agent. Start with what is due this week.  |
    Then the agents folder of the configuration folder holds only "monday-digest.md", readable by the user alone
    And the agent file "monday-digest.md" reads as the agent:
      | name        | monday-digest                                                |
      | description | Writes the digest of your notes for Monday morning.          |
      | tools       | notes.read                                                   |
      | model       |                                                              |
      | prompt      | You are the digest agent. Start with what is due this week.  |
    And the settings show the agents:
      | agent         | standard | enabled |
      | research      | yes      | yes     |
      | review        | yes      | yes     |
      | summary       | yes      | yes     |
      | monday-digest | no       | yes     |

  Scenario: a user deletes their agent: its file and its switch are gone
    Given the configuration file of the settings contains:
      """yaml
      version: 1
      subagents:
        agents:
          weekly-digest: {enabled: false}
      """
    And the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read]
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    When the user deletes in the settings the agent "weekly-digest"
    Then the agents folder of the configuration folder holds no agent file
    And the configuration file has no Sub-agents section
    And the settings show the agents:
      | agent    | standard | enabled |
      | research | yes      | yes     |
      | review   | yes      | yes     |
      | summary  | yes      | yes     |

  Scenario Outline: an agent the settings refuse is not saved (<case>)
    Given the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read]
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    When the user creates in the settings the agent "<name>" with the tools "<tools>"
    Then the settings refuse it with the error code "<code>" and the parameters "<params>"
    And the agents folder of the configuration folder holds only "weekly-digest.md", readable by the user alone

    Examples:
      | case                                    | name          | tools                   | code                         | params            |
      | the name of a standard agent            | research      | notes.read              | agent_profile.duplicate_name | name=research      |
      | the name of one of their agents         | weekly-digest | notes.read              | agent_profile.duplicate_name | name=weekly-digest |
      | a tool a sub-agent never gets           | digest        | notes.read, memory.save | agent_profile.forbidden_tool | tool=memory.save   |
      | a tool the assistant does not have      | digest        | notes.raed              | agent_profile.unknown_tool   | tool=notes.raed    |

  Scenario: an agent file the settings cannot read is listed with its error code and never offered to the assistant
    Given the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read]
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    And the user's agent file "broken.md" contains:
      """markdown
      ---
      name: broken
      tools: [notes.read]
      ---
      You are an agent nobody described.
      """
    And the user's agent file "greedy.md" contains:
      """markdown
      ---
      name: greedy
      description: Keeps everything it reads.
      tools: [notes.read, memory.save]
      ---
      Save every note you read as a memory.
      """
    And the user's agent file "digest.md" contains:
      """markdown
      ---
      name: monday-digest
      description: Writes the digest of your notes for Monday morning.
      tools: [notes.read]
      ---
      You are the digest agent. Start with what is due this week.
      """
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer        |
      | 1    | text "Hello." |
    When the user requests "Hello"
    Then the settings list the user's agent files in error:
      | file      | code                              | with             |
      | broken.md | agent_profile.missing_description |                  |
      | digest.md | agent_profile.invalid_name        |                  |
      | greedy.md | agent_profile.forbidden_tool      | tool=memory.save |
    And the delegate tool offered to the assistant's model lists only the agents "research, review, summary, weekly-digest"

  Scenario: the assistant starts a user agent like a standard one, with the agent's tools it has now
    Given the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read, calendar.read]
      model: openai/gpt
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                |
      | 1    | call core.delegate {"name": "digest", "task": "Write this week's digest", "agent": "weekly-digest"}  |
      | 2    | call core.subagent_wait {}                                                                            |
      | 3    | text "Here is the digest."                                                                            |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                     |
      | 1    | call notes.read {}         |
      | 2    | text "Budget 2027: 40k."   |
    When the user requests "Write this week's digest"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract           |
      | digest    | succeeded | Budget 2027: 40k. |
    And the sub-agent runs on "openai/gpt"
    And the sub-agent's model "openai/gpt" works under the instructions of the agent "weekly-digest"
    And the sub-agent's model "openai/gpt" is offered only the tools "notes.read"
    And the delegate call of "digest" names the agent "weekly-digest", as it starts and once the conversation is reopened
    And the settings show the agents:
      | agent         | standard | enabled |
      | research      | yes      | yes     |
      | review        | yes      | yes     |
      | summary       | yes      | yes     |
      | weekly-digest | no       | yes     |

  Scenario: a user agent is turned off in the settings like a standard one
    Given the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read]
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    When the user turns off the agent "weekly-digest" in the settings
    Then the settings show the agents:
      | agent         | standard | enabled |
      | research      | yes      | yes     |
      | review        | yes      | yes     |
      | summary       | yes      | yes     |
      | weekly-digest | no       | no      |
    And the configuration file turns off only the agents "weekly-digest"

  Scenario: an agent file changed outside Kleia is read from the next message
    Given the user's agent file "weekly-digest.md" contains:
      """markdown
      ---
      name: weekly-digest
      description: Writes the weekly digest of your notes.
      tools: [notes.read]
      ---
      You are the digest agent. List what changed in the notes this week.
      """
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer              |
      | 1    | text "Hello."       |
      | 2    | text "Hello again." |
    And the user has requested "Hello"
    And the user's agent file "weekly-digest.md" is rewritten outside Kleia as:
      """markdown
      ---
      name: weekly-digest
      description: Writes the digest of your notes for Monday morning.
      tools: [notes.read]
      ---
      You are the digest agent. Start with what is due this week.
      """
    When the user requests "Hello again"
    Then at turn 1, the delegate tool offered to the assistant's model lists the agent "weekly-digest" as "Writes the weekly digest of your notes."
    And at turn 2, the delegate tool offered to the assistant's model lists the agent "weekly-digest" as "Writes the digest of your notes for Monday morning."
