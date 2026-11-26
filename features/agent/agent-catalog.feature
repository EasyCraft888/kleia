# language: en
Feature: Starting a sub-agent from the catalog of agents
  An agent profile describes a reusable sub-agent: a name, a description, a
  system prompt, the tools it uses and optionally a model it prefers. Kleia
  ships standard agents (research, review, summary), and the assistant
  starts one by name with "core.delegate" and its "agent" argument, instead
  of listing the tools itself.

  The sub-agent then works under the agent's instructions, after the ones
  every sub-agent gets, with the agent's tools the assistant has right now:
  a tool the assistant lacks (its module disabled) is left out, and an agent
  with none left is refused with "subagent.agent_unavailable". An agent not
  in the catalog is refused with "subagent.unknown_agent", and an agent
  given its tools as well is refused as invalid arguments: the agent owns
  its tools.

  The model named in the delegation wins; otherwise the agent's model, when
  it is offered and allowed (a conversation on a local model only delegates
  to local models); otherwise the conversation's model. The agent's model is
  a preference, never a reason to refuse.

  A sub-agent started from the catalog goes through the same security core,
  journal, taint, costs and background run as any other (E37), and its
  delegate call names the agent it was started from. The assistant reads the
  catalog's agents, each with its description, in the description of the
  delegate tool.

  The user turns each agent on or off in Settings › Sub-agents (E39-2); a
  standard agent is on until the user turns it off. Only the agents turned
  on are listed in the delegate tool, and a delegation to an agent turned
  off is refused with "subagent.agent_disabled": the switch applies from the
  next message, without a restart. The configuration file keeps only the
  switches that differ from the default, under "subagents.agents.<name>",
  and they survive a reload. A name there that is not in the catalog is kept
  as it is and changes nothing; a name that is not a valid agent name starts
  the application in safe mode.

  Background:
    Given the models offered are:
      | model            | runs   |
      | anthropic/claude | remote |
      | openai/gpt       | remote |
      | lmstudio/qwen    | local  |
      | ollama/llama     | local  |
    And a rule "notes.read" at level "auto"
    And a read-only tool "notes.read"
    And the tool "notes.read" responds "Note A: budget 2027 is 40k"
    And a rule "web.search" at level "auto"
    And a read-only tool "web.search" whose output is untrusted
    And the catalog holds the agent:
      """markdown
      ---
      name: research
      description: Searches the web and your notes, then reports sourced findings.
      tools: [notes.read, web.search, files.delete]
      model: openai/gpt
      ---
      You are a research agent. Cite the note or the page behind every finding.
      """
    And the catalog holds the agent:
      """markdown
      ---
      name: drafter
      description: Drafts a first version of a text from your notes.
      tools: [notes.read]
      model: mistral/large
      ---
      You are a drafting agent. Write plainly, in short paragraphs.
      """
    And the catalog holds the agent:
      """markdown
      ---
      name: archivist
      description: Files documents into the archive.
      tools: [files.delete]
      ---
      You are an archivist. File each document where it belongs.
      """

  @E39-1
  Scenario: an agent of the catalog works under its instructions, with the tools the assistant has, on its model
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                              |
      | 1    | call core.delegate {"name": "scout", "task": "Find the 2027 budget", "agent": "research"}          |
      | 2    | call core.subagent_wait {}                                                                          |
      | 3    | text "The budget is 40k."                                                                           |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                         |
      | 1    | call web.search {}             |
      | 2    | text "Budget 2027: 40k, per note A." |
    When the user requests "Find the 2027 budget"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue   | extract                 |
      | core.delegate | success | sub-agent scout started |
    And at turn 3, the wait returns:
      | sub-agent | ends      | extract                      |
      | scout     | succeeded | Budget 2027: 40k, per note A. |
    And the sub-agent runs on "openai/gpt"
    And the sub-agent's model "openai/gpt" works under the instructions of the agent "research"
    And the sub-agent's model "openai/gpt" receives only the task "Find the 2027 budget"
    And the sub-agent's model "openai/gpt" is offered only the tools "notes.read, web.search"
    And the journal records "web.search" on the user's conversation with the chain "agent > subagent:scout"
    And the user's conversation is tainted
    And the delegate call of "scout" names the agent "research", as it starts and once the conversation is reopened

  @E39-1
  Scenario Outline: the model of a sub-agent started from the catalog (<case>)
    Given the conversation runs on "<conversation model>"
    And the assistant's model answers in turn:
      | turn | answer                         |
      | 1    | call core.delegate <arguments> |
      | 2    | call core.subagent_wait {}     |
      | 3    | text "Done."                   |
    And the sub-agent's model "<runs on>" answers in turn:
      | turn | answer                   |
      | 1    | text "Budget 2027: 40k." |
    When the user requests "Find the 2027 budget"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract           |
      | scout     | succeeded | Budget 2027: 40k. |
    And the sub-agent runs on "<runs on>"

    Examples:
      | case                                          | conversation model | arguments                                                                                              | runs on          |
      | the agent's model                             | anthropic/claude   | {"name": "scout", "task": "Find the 2027 budget", "agent": "research"}                                 | openai/gpt       |
      | the model named in the delegation wins        | anthropic/claude   | {"name": "scout", "task": "Find the 2027 budget", "agent": "research", "model": "anthropic/claude"}    | anthropic/claude |
      | a remote agent's model from a local one       | lmstudio/qwen      | {"name": "scout", "task": "Find the 2027 budget", "agent": "research"}                                 | lmstudio/qwen    |
      | an agent's model that is not offered          | anthropic/claude   | {"name": "scout", "task": "Find the 2027 budget", "agent": "drafter"}                                  | anthropic/claude |

  @E39-1
  Scenario Outline: a delegation to an agent outside the catalog's rules is refused before any sub-agent model is called (<case>)
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                         |
      | 1    | call core.delegate <arguments> |
      | 2    | text "Understood."             |
    When the user requests "Archive my notes"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue | extract   |
      | core.delegate | error | <refusal> |
    And no sub-agent model was called

    Examples:
      | case                                 | arguments                                                                                     | refusal                    |
      | an agent not in the catalog          | {"name": "clerk", "task": "Archive the notes", "agent": "accountant"}                         | subagent.unknown_agent     |
      | an agent with none of its tools left | {"name": "clerk", "task": "Archive the notes", "agent": "archivist"}                          | subagent.agent_unavailable |
      | an agent given its tools as well     | {"name": "clerk", "task": "Archive the notes", "agent": "research", "tools": ["notes.read"]} | invalid_args               |

  @E39-1
  Scenario: the assistant reads the catalog's agents, with their descriptions, in the delegate tool
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer           |
      | 1    | text "Hello."    |
    When the user requests "Hello"
    Then the delegate tool offered to the assistant's model lists the agents:
      | agent    | description                                                      |
      | research | Searches the web and your notes, then reports sourced findings. |
      | drafter  | Drafts a first version of a text from your notes.               |

  @E39-1
  Scenario: Kleia ships the standard agents research, review and summary
    Given the catalog holds only the standard agents Kleia ships
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer           |
      | 1    | text "Hello."    |
    When the user requests "Hello"
    Then the delegate tool offered to the assistant's model lists the agents "research, review, summary", each with its description

  @E39-2
  Scenario: only the agents turned on are listed in the delegate tool
    Given the user turned off the agent "drafter"
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer           |
      | 1    | text "Hello."    |
    When the user requests "Hello"
    Then the delegate tool offered to the assistant's model lists only the agents "research"

  @E39-2
  Scenario: a delegation to an agent turned off is refused before any sub-agent model is called
    Given the user turned off the agent "research"
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                      |
      | 1    | call core.delegate {"name": "scout", "task": "Find the 2027 budget", "agent": "research"}  |
      | 2    | text "Understood."                                                                          |
    When the user requests "Find the 2027 budget"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue | extract                 |
      | core.delegate | error | subagent.agent_disabled |
    And no sub-agent model was called

  @E39-2
  Scenario: an agent turned off between two messages is gone from the next one, without a restart
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                 |
      | 1    | text "Hello."          |
      | 2    | text "Hello again."    |
    And the user has requested "Hello"
    And the user turned off the agent "drafter"
    When the user requests "Hello again"
    Then at turn 1, the delegate tool offered to the assistant's model lists only the agents "research, drafter"
    And at turn 2, the delegate tool offered to the assistant's model lists only the agents "research"

  @E39-2
  Scenario: an agent turned off in the settings is saved alone in the configuration file and stays off after a reload
    Given the user never changed the agents' switches
    When the user turns off the agent "review" in the settings
    Then the settings show the agents:
      | agent    | standard | enabled |
      | research | yes      | yes     |
      | review   | yes      | no      |
      | summary  | yes      | yes     |
    And the configuration file turns off only the agents "review"
    And once the configuration is reloaded, the settings show the agent "review" turned off

  @E39-2
  Scenario: an agent turned back on leaves the configuration file without a Sub-agents section
    Given the configuration file of the settings contains:
      """yaml
      version: 1
      subagents:
        agents:
          review: {enabled: false}
      """
    When the user turns on the agent "review" in the settings
    Then the configuration file has no Sub-agents section
    And once the configuration is reloaded, the settings show the agent "review" turned on

  @E39-2
  Scenario: a switch of an agent outside the catalog is kept as it is and changes nothing
    Given the configuration file of the settings contains:
      """yaml
      version: 1
      subagents:
        agents:
          translator: {enabled: false}
      """
    When the user turns off the agent "review" in the settings
    Then the configuration file of the settings loaded without a problem
    And the settings show the agents:
      | agent    | standard | enabled |
      | research | yes      | yes     |
      | review   | yes      | no      |
      | summary  | yes      | yes     |
    And the configuration file turns off only the agents "review, translator"

  @E39-2
  Scenario Outline: a switch of an agent with an invalid name starts the application in safe mode (<name>)
    Given a configuration file containing:
      """yaml
      version: 1
      subagents:
        agents:
          "<name>": {enabled: false}
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "subagents.agents"
    And the message mentions "<name>"
    And the application starts in safe mode

    Examples:
      | name                                     |
      | Review                                   |
      | my agent                                 |
      | an-agent-name-longer-than-32-characters  |
