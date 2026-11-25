# language: en
Feature: Delegating a sub-task to a sub-agent
  The assistant can hand a sub-task to a sub-agent with the tool
  "core.delegate": a name, the task, the tools it may use (a subset of the
  assistant's own) and optionally a model among the offered ones, the
  conversation's model otherwise. The sub-agent starts from the task alone,
  not from the conversation, and its final answer is the tool's result.

  A sub-agent never escapes the security core: each of its calls goes
  through the same policy, confirmations and journal as the assistant's, on
  the user's conversation, and says who asks ("agent > subagent:<name>"). It
  inherits the conversation's taint and passes its own back. It stops with
  the user's request, after 10 turns of its own at most, and is not cut by
  the default tool timeout. It has its own scratchpad, gone with the call.

  A conversation on a local model only delegates to local models.

  Each model call of a sub-agent is priced at the time of the exchange and
  recorded on the user's conversation with the sub-agent's provider and
  model, whatever the outcome of the delegation. It is saved with the
  delegation's result, so the answer's usage line, the conversation's total,
  the costs screen and the monthly budget all count it. A budget reached
  sends its alert; it does not stop the sub-agent.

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
    And a rule "notes.create" at level "confirm"
    And a side-effect tool "notes.create"
    And a rule "files.write" at level "auto"
    And a side-effect tool "files.write"
    And a rule "web.search" at level "auto"
    And a read-only tool "web.search" whose output is untrusted
    And a rule "core.ask_user" at level "auto"
    And a read-only tool "core.ask_user"

  @E37-1
  Scenario: a sub-agent works from the task alone with its tools and its answer is the result
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                       |
      | 1    | call core.delegate {"name": "research", "task": "Compare notes A, B and C", "tools": ["notes.read"], "model": "lmstudio/qwen"} |
      | 2    | text "Here is the comparison."                                                                                               |
    And the sub-agent's model "lmstudio/qwen" answers in turn:
      | turn | answer                         |
      | 1    | call notes.read {}             |
      | 2    | text "A and C agree, B differs." |
    When the user requests "Compare my three notes"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue   | extract                   |
      | core.delegate | success | A and C agree, B differs. |
    And the sub-agent runs on "lmstudio/qwen"
    And the sub-agent's model "lmstudio/qwen" receives only the task "Compare notes A, B and C"
    And the sub-agent's model "lmstudio/qwen" is offered only the tools "notes.read"
    And the journal records "notes.read" on the user's conversation with the chain "agent > subagent:research"
    And the journal records "core.delegate" on the user's conversation with the chain "agent"

  @E37-1
  Scenario: without a model, the sub-agent runs on the conversation's model
    Given the conversation runs on "openai/gpt"
    And the assistant's model answers in turn:
      | turn | answer                                                                                     |
      | 1    | call core.delegate {"name": "research", "task": "Summarise note A", "tools": ["notes.read"]} |
      | 2    | text "Done."                                                                               |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                   |
      | 1    | text "Budget 2027: 40k." |
    When the user requests "Summarise note A"
    Then the delegation ends with "succeeded"
    And the sub-agent runs on "openai/gpt"

  @E37-1
  Scenario: a conversation on a local model delegates to another local model
    Given the conversation runs on "lmstudio/qwen"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                 |
      | 1    | call core.delegate {"name": "research", "task": "Summarise note A", "tools": ["notes.read"], "model": "ollama/llama"} |
      | 2    | text "Done."                                                                                                           |
    And the sub-agent's model "ollama/llama" answers in turn:
      | turn | answer                   |
      | 1    | text "Budget 2027: 40k." |
    When the user requests "Summarise note A"
    Then the delegation ends with "succeeded"
    And the sub-agent runs on "ollama/llama"

  @E37-1
  Scenario Outline: a delegation outside the rules is refused before any sub-agent model is called (<case>)
    Given the conversation runs on "<conversation model>"
    And the assistant's model answers in turn:
      | turn | answer                          |
      | 1    | call core.delegate <arguments>  |
      | 2    | text "Understood."              |
    When the user requests "Compare my notes"
    Then the delegation ends with "invalid arguments"
    And no sub-agent model was called

    Examples:
      | case                         | conversation model | arguments                                                                                                    |
      | a tool the assistant lacks   | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["files.delete"]}                                           |
      | the delegate tool itself     | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["notes.read", "core.delegate"]}                            |
      | the question to the user     | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["core.ask_user"]}                                          |
      | an unknown model             | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["notes.read"], "model": "mistral/large"}                  |
      | a blank task                 | anthropic/claude   | {"name": "research", "task": "   ", "tools": ["notes.read"]}                                                 |
      | a name that is not a slug    | anthropic/claude   | {"name": "Research Team", "task": "Compare", "tools": ["notes.read"]}                                        |
      | a remote model from a local one | lmstudio/qwen   | {"name": "research", "task": "Compare", "tools": ["notes.read"], "model": "anthropic/claude"}               |

  @E37-1
  Scenario: a confirmation asked by a sub-agent names it, and a refusal goes back to it
    Given the conversation runs on "anthropic/claude"
    And the user refuses with the note "Not now"
    And the assistant's model answers in turn:
      | turn | answer                                                                                          |
      | 1    | call core.delegate {"name": "research", "task": "File the summary", "tools": ["notes.create"]} |
      | 2    | text "The sub-agent could not file it."                                                        |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                                   |
      | 1    | call notes.create {"title": "Summary"}   |
      | 2    | text "The user refused the note."        |
    When the user requests "File a summary"
    Then a validation is requested for "notes.create" on the user's conversation with the chain "agent > subagent:research"
    And at turn 2, the sub-agent's model "anthropic/claude" receives the following results:
      | tool         | issue | extract |
      | notes.create | error | Not now |
    And the delegation ends with "succeeded"

  @E37-1
  Scenario: a sub-agent of a tainted conversation starts tainted
    Given the conversation runs on "anthropic/claude"
    And the conversation is already tainted
    And the user approves
    And the assistant's model answers in turn:
      | turn | answer                                                                                         |
      | 1    | call core.delegate {"name": "research", "task": "Save the summary", "tools": ["files.write"]} |
      | 2    | text "Saved."                                                                                  |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                                   |
      | 1    | call files.write {"path": "summary.md"}  |
      | 2    | text "Saved."                            |
    When the user requests "Save a summary"
    Then a validation is requested because of the taint
    And a validation is requested for "files.write" on the user's conversation with the chain "agent > subagent:research"

  @E37-1
  Scenario: a sub-agent that reads external content taints the conversation
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                         |
      | 1    | call core.delegate {"name": "research", "task": "Search the web", "tools": ["web.search"]}    |
      | 2    | text "Here is what the web says."                                                              |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                          |
      | 1    | call web.search {}              |
      | 2    | text "The web says 42."         |
    When the user requests "Search the web"
    Then the delegation ends with "succeeded"
    And the result of the delegation reaches the assistant's model as external content
    And the user's conversation is tainted

  @E37-1
  Scenario: stopping the user's request stops the sub-agent
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                        |
      | 1    | call core.delegate {"name": "research", "task": "Compare the notes", "tools": ["notes.read"]} |
      | 2    | text "Never reached."                                                                         |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer |
      | 1    | hang   |
    When the user requests "Compare my notes" then stops the request while the sub-agent works
    Then the user's request is cancelled
    And the delegation ends with "cancelled"
    And the assistant's model was called 1 time

  @E37-1
  Scenario: a sub-agent that never concludes stops after its own 10 turns
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                        |
      | 1    | call core.delegate {"name": "research", "task": "Compare the notes", "tools": ["notes.read"]} |
      | 2    | text "The sub-agent did not conclude."                                                       |
    And the sub-agent's model "anthropic/claude" requests "notes.read" at every turn, without ever concluding
    When the user requests "Compare my notes"
    Then the delegation ends with "failed"
    And at turn 2, the assistant's model receives the following results:
      | tool          | issue | extract          |
      | core.delegate | error | agent.turn_limit |
    And the sub-agent's model "anthropic/claude" was called 10 times

  @E37-1
  Scenario: a sub-agent is not cut by the default tool timeout
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                       |
      | 1    | call core.delegate {"name": "research", "task": "Think it over", "tools": ["notes.read"]}   |
      | 2    | text "Done."                                                                                 |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                 |
      | 1    | text "Thought it over." |
    And the sub-agent's model "anthropic/claude" takes longer than the default tool timeout to answer
    When the user requests "Think it over"
    Then the delegation ends with "succeeded"

  @E37-1
  Scenario: a sub-agent has its own scratchpad, and nothing of it outlives the call
    Given the conversation runs on "anthropic/claude"
    And the assistant has the scratchpad tools
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                  |
      | 1    | call scratchpad.write {"content": "Parent plan"}                                                                        |
      | 2    | call core.delegate {"name": "research", "task": "Take notes", "tools": ["scratchpad.read", "scratchpad.write"]}        |
      | 3    | call core.delegate {"name": "research", "task": "Read your notes", "tools": ["scratchpad.read"]}                       |
      | 4    | text "Done."                                                                                                            |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                                           |
      | 1    | call scratchpad.read {}                          |
      | 2    | call scratchpad.write {"content": "Sub notes"}   |
      | 3    | text "Noted."                                    |
      | 4    | call scratchpad.read {}                          |
      | 5    | text "Nothing left."                             |
    When the user requests "Plan, then research"
    Then at turn 3, the sub-agent's model "anthropic/claude" receives the following results:
      | tool             | issue   | extract |
      | scratchpad.write | success |         |
    And the sub-agents read their scratchpad 2 times, never finding "Parent plan" nor "Sub notes"
    And the scratchpad of the user's conversation is "Parent plan"

  @E37-2
  Scenario: each model call of a sub-agent is recorded on the user's conversation with the sub-agent's model
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
      | openai    | gpt    | 1     | 2      |
    And the conversation runs on "anthropic/claude"
    And each call to "anthropic/claude" uses 1000000 input and 100000 output tokens
    And each call to "openai/gpt" uses 1000000 input and 500000 output tokens
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                 |
      | 1    | call core.delegate {"name": "research", "task": "Compare notes A and B", "tools": ["notes.read"], "model": "openai/gpt"} |
      | 2    | text "Here is the comparison."                                                                                         |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                 |
      | 1    | call notes.read {}     |
      | 2    | text "A and B agree."  |
    When the user requests "Compare my notes"
    Then the delegation ends with "succeeded"
    And the usage ledger holds, for the user's conversation:
      | provider  | model  | calls | input   | output  | cost |
      | anthropic | claude | 2     | 2000000 | 200000  | 9.00 |
      | openai    | gpt    | 2     | 2000000 | 1000000 | 4.00 |

  @E37-2
  Scenario: the answer's usage line, the conversation's total and the costs screen include the sub-agent's calls
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
      | openai    | gpt    | 1     | 2      |
    And the conversation runs on "anthropic/claude"
    And each call to "anthropic/claude" uses 1000000 input and 100000 output tokens
    And each call to "openai/gpt" uses 1000000 input and 500000 output tokens
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                 |
      | 1    | call core.delegate {"name": "research", "task": "Compare notes A and B", "tools": ["notes.read"], "model": "openai/gpt"} |
      | 2    | text "Here is the comparison."                                                                                         |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                 |
      | 1    | call notes.read {}     |
      | 2    | text "A and B agree."  |
    When the user requests "Compare my notes"
    Then once the conversation is reopened, the answer's usage line holds these calls, in order:
      | call of        | sub-agent model | input   | output | cost |
      | the assistant  |                 | 1000000 | 100000 | 4.50 |
      | the delegation | openai/gpt      | 1000000 | 500000 | 2.00 |
      | the delegation | openai/gpt      | 1000000 | 500000 | 2.00 |
      | the assistant  |                 | 1000000 | 100000 | 4.50 |
    And the conversation's total in the header is 13.00 EUR, the sum of the answer's usage line
    And the costs screen counts 13.00 EUR for the user's conversation, on the models "claude (anthropic), gpt (openai)"

  @E37-2
  Scenario: a sub-agent that never concludes still has each of its model calls recorded and on the answer's line
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
      | openai    | gpt    | 1     | 2      |
    And the conversation runs on "anthropic/claude"
    And each call to "anthropic/claude" uses 1000000 input and 100000 output tokens
    And each call to "openai/gpt" uses 1000000 input and 500000 output tokens
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                  |
      | 1    | call core.delegate {"name": "research", "task": "Compare the notes", "tools": ["notes.read"], "model": "openai/gpt"}   |
      | 2    | text "The sub-agent did not conclude."                                                                                 |
    And the sub-agent's model "openai/gpt" requests "notes.read" at every turn, without ever concluding
    When the user requests "Compare my notes"
    Then the delegation ends with "failed"
    And the usage ledger holds, for the user's conversation:
      | provider  | model  | calls | input    | output  | cost  |
      | anthropic | claude | 2     | 2000000  | 200000  | 9.00  |
      | openai    | gpt    | 10    | 10000000 | 5000000 | 20.00 |
    And once the conversation is reopened, the answer's usage line holds 10 calls of the sub-agent on "openai/gpt", tagged with the delegation

  @E37-2
  Scenario: the spending of a sub-agent counts toward the monthly budget and its alert fires, without stopping it
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
      | openai    | gpt    | 1     | 2      |
    And a monthly budget of 3.00 EUR for the delegation
    And the conversation runs on "anthropic/claude"
    And each call to "anthropic/claude" uses 100000 input and 10000 output tokens
    And each call to "openai/gpt" uses 1000000 input and 500000 output tokens
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                 |
      | 1    | call core.delegate {"name": "research", "task": "Compare notes A and B", "tools": ["notes.read"], "model": "openai/gpt"} |
      | 2    | text "Here is the comparison."                                                                                         |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                 |
      | 1    | call notes.read {}     |
      | 2    | text "A and B agree."  |
    When the user requests "Compare my notes"
    Then the delegation ends with "succeeded"
    And one budget alert was sent, for 4.00 EUR spent of 3.00 EUR
    And the monthly budget of the delegation is "exceeded" with 4.90 EUR spent of 3.00 EUR
