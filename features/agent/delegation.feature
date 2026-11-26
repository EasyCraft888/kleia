# language: en
Feature: Delegating a sub-task to a sub-agent
  The assistant can hand a sub-task to a sub-agent with the tool
  "core.delegate": a name, the task, the tools it may use (a subset of the
  assistant's own) and optionally a model among the offered ones, the
  conversation's model otherwise. The sub-agent starts from the task alone,
  not from the conversation, and the assistant reads its final answer with
  "core.subagent_wait".

  A sub-agent never escapes the security core: each of its calls goes
  through the same policy, confirmations and journal as the assistant's, on
  the user's conversation, and says who asks ("agent > subagent:<name>"). It
  inherits the conversation's taint and passes its own back. It stops with
  the user's message, after 10 turns of its own at most, and is not cut by
  the default tool timeout. It has its own scratchpad, gone with it.

  A conversation on a local model only delegates to local models.

  Each model call of a sub-agent is priced at the time of the exchange and
  recorded on the user's conversation with the sub-agent's provider and
  model, whatever the outcome of the delegation. It is saved on the delegate
  call once the sub-agent ended, so the answer's usage line, the
  conversation's total, the costs screen and the monthly budget all count
  it. A budget reached sends its alert; it does not stop the sub-agent.

  Sub-agents work in the background (E37-3): "core.delegate" starts one and
  returns at once, the assistant keeps working, reads the results with
  "core.subagent_wait" (default: every sub-agent not read yet) and stops one
  with "core.subagent_stop". At most the number chosen in Settings ›
  Sub-agents run at the same moment in a conversation (1 to 8, 3 by
  default); over it, a delegation is refused with "subagent.limit_reached".
  A failure of one sub-agent never stops another. Each confirmation of a
  sub-agent carries its delegate call and the sub-agent's name, so the
  interface attaches it to that delegate block. A sub-agent still running
  when the user's message ends is stopped, and its delegate block keeps that
  state and its usage. A sub-agent's result taints the conversation when the
  assistant reads it through the wait. A sub-agent never gets the delegate,
  wait or stop tools, the question to the user, nor the saving of a memory:
  it may search the memories, and what must outlive the conversation is
  saved by the assistant.

  While a sub-agent works, its delegate block shows its name, the model it
  runs on (the conversation's when none was named), its current step and a
  Cancel button (E37-4). The user cancels one sub-agent alone, by its
  delegate call: it ends "subagent.cancelled_by_user", the assistant's next
  wait reports it, its usage is kept, a confirmation it was waiting for
  leaves the dialog, and the request and the other sub-agents go on. A
  cancel once the sub-agent ended changes nothing. A step tells the tool a
  sub-agent runs and when the call returned, never its arguments.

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
    And a rule "memory.save" at level "auto"
    And a side-effect tool "memory.save"
    And a rule "memory.search" at level "auto"
    And a read-only tool "memory.search"

  @E37-1 @E37-3
  Scenario: a sub-agent works from the task alone with its tools and its answer comes back through the wait
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                       |
      | 1    | call core.delegate {"name": "research", "task": "Compare notes A, B and C", "tools": ["notes.read"], "model": "lmstudio/qwen"} |
      | 2    | call core.subagent_wait {}                                                                                                   |
      | 3    | text "Here is the comparison."                                                                                               |
    And the sub-agent's model "lmstudio/qwen" answers in turn:
      | turn | answer                         |
      | 1    | call notes.read {}             |
      | 2    | text "A and C agree, B differs." |
    When the user requests "Compare my three notes"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue   | extract                    |
      | core.delegate | success | sub-agent research started |
    And at turn 3, the wait returns:
      | sub-agent | ends      | extract                   |
      | research  | succeeded | A and C agree, B differs. |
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
      | 2    | call core.subagent_wait {}                                                                 |
      | 3    | text "Done."                                                                               |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                   |
      | 1    | text "Budget 2027: 40k." |
    When the user requests "Summarise note A"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract           |
      | research  | succeeded | Budget 2027: 40k. |
    And the sub-agent runs on "openai/gpt"

  @E37-1
  Scenario: a conversation on a local model delegates to another local model
    Given the conversation runs on "lmstudio/qwen"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                 |
      | 1    | call core.delegate {"name": "research", "task": "Summarise note A", "tools": ["notes.read"], "model": "ollama/llama"} |
      | 2    | call core.subagent_wait {}                                                                                             |
      | 3    | text "Done."                                                                                                           |
    And the sub-agent's model "ollama/llama" answers in turn:
      | turn | answer                   |
      | 1    | text "Budget 2027: 40k." |
    When the user requests "Summarise note A"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract           |
      | research  | succeeded | Budget 2027: 40k. |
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

    @E37-3
    Examples: the tools a sub-agent never gets
      | case                         | conversation model | arguments                                                                                                    |
      | the wait for sub-agents      | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["notes.read", "core.subagent_wait"]}                      |
      | the stop of a sub-agent      | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["notes.read", "core.subagent_stop"]}                      |
      | the memory                   | anthropic/claude   | {"name": "research", "task": "Compare", "tools": ["notes.read", "memory.save"]}                             |


  @E37-1
  Scenario: a confirmation asked by a sub-agent names it, and a refusal goes back to it
    Given the conversation runs on "anthropic/claude"
    And the user refuses with the note "Not now"
    And the assistant's model answers in turn:
      | turn | answer                                                                                          |
      | 1    | call core.delegate {"name": "research", "task": "File the summary", "tools": ["notes.create"]} |
      | 2    | call core.subagent_wait {}                                                                      |
      | 3    | text "The sub-agent could not file it."                                                        |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                                   |
      | 1    | call notes.create {"title": "Summary"}   |
      | 2    | text "The user refused the note."        |
    When the user requests "File a summary"
    Then a validation is requested for "notes.create" on the user's conversation with the chain "agent > subagent:research"
    And at turn 2, the sub-agent's model "anthropic/claude" receives the following results:
      | tool         | issue | extract |
      | notes.create | error | Not now |
    And at turn 3, the wait returns:
      | sub-agent | ends      | extract                    |
      | research  | succeeded | The user refused the note. |

  @E37-1
  Scenario: a sub-agent of a tainted conversation starts tainted
    Given the conversation runs on "anthropic/claude"
    And the conversation is already tainted
    And the user approves
    And the assistant's model answers in turn:
      | turn | answer                                                                                         |
      | 1    | call core.delegate {"name": "research", "task": "Save the summary", "tools": ["files.write"]} |
      | 2    | call core.subagent_wait {}                                                                     |
      | 3    | text "Saved."                                                                                  |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                                   |
      | 1    | call files.write {"path": "summary.md"}  |
      | 2    | text "Saved."                            |
    When the user requests "Save a summary"
    Then a validation is requested because of the taint
    And a validation is requested for "files.write" on the user's conversation with the chain "agent > subagent:research"

  @E37-1 @E37-3
  Scenario: a sub-agent that reads external content taints the conversation through the wait
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                         |
      | 1    | call core.delegate {"name": "research", "task": "Search the web", "tools": ["web.search"]}    |
      | 2    | call core.subagent_wait {}                                                                     |
      | 3    | text "Here is what the web says."                                                              |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                          |
      | 1    | call web.search {}              |
      | 2    | text "The web says 42."         |
    When the user requests "Search the web"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract          |
      | research  | succeeded | The web says 42. |
    And the result of the wait reaches the assistant's model as external content
    And the user's conversation is tainted

  @E37-1 @E37-3 @E37-4
  Scenario: cancelling the user's message stops every sub-agent still working
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                              |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"]}     |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}   |
      | 2    | call core.subagent_wait {}                                                                          |
      | 3    | text "Never reached."                                                                               |
    And the sub-agent "research" answers in turn:
      | turn | answer |
      | 1    | hang   |
    And the sub-agent "minutes" answers in turn:
      | turn | answer |
      | 1    | hang   |
    When the user requests "Compare the offers and summarise the minutes" then stops the request while the assistant waits for its sub-agents
    Then the user's request is cancelled
    And the interface is told the end of the sub-agents:
      | sub-agent | ends                      |
      | research  | stopped, the answer ended |
      | minutes   | stopped, the answer ended |
    And the assistant's model was called 2 times

  @E37-1
  Scenario: a sub-agent that never concludes stops after its own 10 turns
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                        |
      | 1    | call core.delegate {"name": "research", "task": "Compare the notes", "tools": ["notes.read"]} |
      | 2    | call core.subagent_wait {}                                                                    |
      | 3    | text "The sub-agent did not conclude."                                                       |
    And the sub-agent's model "anthropic/claude" requests "notes.read" at every turn, without ever concluding
    When the user requests "Compare my notes"
    Then at turn 3, the wait returns:
      | sub-agent | ends   | extract          |
      | research  | failed | agent.turn_limit |
    And the sub-agent's model "anthropic/claude" was called 10 times

  @E37-1
  Scenario: a sub-agent is not cut by the default tool timeout
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                       |
      | 1    | call core.delegate {"name": "research", "task": "Think it over", "tools": ["notes.read"]}   |
      | 2    | call core.subagent_wait {}                                                                   |
      | 3    | text "Done."                                                                                 |
    And the sub-agent's model "anthropic/claude" answers in turn:
      | turn | answer                 |
      | 1    | text "Thought it over." |
    And the sub-agent's model "anthropic/claude" takes longer than the default tool timeout to answer
    When the user requests "Think it over"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract          |
      | research  | succeeded | Thought it over. |

  @E37-1
  Scenario: a sub-agent has its own scratchpad, and nothing of it outlives the sub-agent
    Given the conversation runs on "anthropic/claude"
    And the assistant has the scratchpad tools
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                  |
      | 1    | call scratchpad.write {"content": "Parent plan"}                                                                        |
      | 2    | call core.delegate {"name": "research", "task": "Take notes", "tools": ["scratchpad.read", "scratchpad.write"]}        |
      | 3    | call core.subagent_wait {}                                                                                              |
      | 4    | call core.delegate {"name": "review", "task": "Read your notes", "tools": ["scratchpad.read"]}                         |
      | 5    | call core.subagent_wait {}                                                                                              |
      | 6    | text "Done."                                                                                                            |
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
      | 2    | call core.subagent_wait {}                                                                                             |
      | 3    | text "Here is the comparison."                                                                                         |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                 |
      | 1    | call notes.read {}     |
      | 2    | text "A and B agree."  |
    When the user requests "Compare my notes"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract        |
      | research  | succeeded | A and B agree. |
    And the usage ledger holds, for the user's conversation:
      | provider  | model  | calls | input   | output  | cost  |
      | anthropic | claude | 3     | 3000000 | 300000  | 13.50 |
      | openai    | gpt    | 2     | 2000000 | 1000000 | 4.00  |

  @E37-2 @E37-3
  Scenario: the answer's usage line, the conversation's total and the costs screen include the sub-agent's calls, on its delegate call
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
      | 2    | call core.subagent_wait {}                                                                                             |
      | 3    | text "Here is the comparison."                                                                                         |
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
      | the assistant  |                 | 1000000 | 100000 | 4.50 |
    And the conversation's total in the header is 17.50 EUR, the sum of the answer's usage line
    And the costs screen counts 17.50 EUR for the user's conversation, on the models "claude (anthropic), gpt (openai)"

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
      | 2    | call core.subagent_wait {}                                                                                              |
      | 3    | text "The sub-agent did not conclude."                                                                                 |
    And the sub-agent's model "openai/gpt" requests "notes.read" at every turn, without ever concluding
    When the user requests "Compare my notes"
    Then at turn 3, the wait returns:
      | sub-agent | ends   | extract          |
      | research  | failed | agent.turn_limit |
    And the usage ledger holds, for the user's conversation:
      | provider  | model  | calls | input    | output  | cost  |
      | anthropic | claude | 3     | 3000000  | 300000  | 13.50 |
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
      | 2    | call core.subagent_wait {}                                                                                             |
      | 3    | text "Here is the comparison."                                                                                         |
    And the sub-agent's model "openai/gpt" answers in turn:
      | turn | answer                 |
      | 1    | call notes.read {}     |
      | 2    | text "A and B agree."  |
    When the user requests "Compare my notes"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract        |
      | research  | succeeded | A and B agree. |
    And one budget alert was sent, for 4.00 EUR spent of 3.00 EUR
    And the monthly budget of the delegation is "exceeded" with 5.35 EUR spent of 3.00 EUR

  @E37-3
  Scenario: a sub-agent may search the memories
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                         |
      | 1    | call core.delegate {"name": "research", "task": "Recall the budget", "tools": ["notes.read", "memory.search"]} |
      | 2    | call core.subagent_wait {}                                                                                     |
      | 3    | text "The budget is 40k."                                                                                      |
    And the sub-agent "research" answers in turn:
      | turn | answer                  |
      | 1    | call memory.search {}   |
      | 2    | text "Budget: 40k."     |
    When the user requests "Recall the budget"
    Then the sub-agent "research" is offered only the tools "memory.search, notes.read"
    And at turn 3, the wait returns:
      | sub-agent | ends      | extract      |
      | research  | succeeded | Budget: 40k. |

  @E37-3
  Scenario: a delegation returns at once, two sub-agents work side by side, and the wait returns both results
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                              |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}   |
      | 1    | call core.delegate {"name": "budget", "task": "Check the budget", "tools": ["notes.read"]}         |
      | 2    | call core.subagent_wait {}                                                                          |
      | 3    | text "The minutes are approved and the budget is 40k."                                              |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                     |
      | 1    | text "Minutes: approved."  |
    And the sub-agent "budget" answers in turn:
      | turn | answer                 |
      | 1    | text "Budget: 40k."    |
    And the sub-agents answer only once the assistant's model has been called 2 times
    When the user requests "Prepare the committee"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue   | extract                  |
      | core.delegate | success | sub-agent minutes started |
      | core.delegate | success | sub-agent budget started  |
    And 2 sub-agents worked at the same moment, never more
    And at turn 3, the wait returns:
      | sub-agent | ends      | extract            |
      | minutes   | succeeded | Minutes: approved. |
      | budget    | succeeded | Budget: 40k.       |

  @E37-3
  Scenario: over the number of sub-agents at once, a delegation is refused, and accepted again once one has ended
    Given the user lets at most 2 sub-agents work at once
    And the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                              |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}   |
      | 1    | call core.delegate {"name": "budget", "task": "Check the budget", "tools": ["notes.read"]}         |
      | 1    | call core.delegate {"name": "travel", "task": "Book the train", "tools": ["notes.read"]}           |
      | 2    | call core.subagent_wait {"names": ["minutes"]}                                                      |
      | 3    | call core.delegate {"name": "travel", "task": "Book the train", "tools": ["notes.read"]}           |
      | 4    | call core.subagent_wait {}                                                                          |
      | 5    | text "All done."                                                                                    |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                     |
      | 1    | text "Minutes: approved."  |
    And the sub-agent "budget" answers in turn:
      | turn | answer              |
      | 1    | text "Budget: 40k." |
    And the sub-agent "travel" answers in turn:
      | turn | answer                 |
      | 1    | text "Train booked."   |
    And the sub-agent "minutes" answers only once the assistant's model has been called 2 times
    And the sub-agent "budget" answers only once the assistant's model has been called 4 times
    When the user requests "Prepare the trip and the committee"
    Then at turn 2, the assistant's model receives the following results:
      | tool          | issue   | extract                   |
      | core.delegate | success | sub-agent minutes started |
      | core.delegate | success | sub-agent budget started  |
      | core.delegate | error   | subagent.limit_reached    |
    And at turn 4, the assistant's model receives the following results:
      | tool          | issue   | extract                  |
      | core.delegate | success | sub-agent travel started |
    And 2 sub-agents worked at the same moment, never more

  @E37-3
  Scenario: stopping one sub-agent leaves the other running
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                              |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"]}     |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}   |
      | 2    | call core.subagent_stop {"name": "research"}                                                        |
      | 3    | call core.subagent_wait {"names": ["minutes"]}                                                      |
      | 4    | text "The minutes are approved."                                                                    |
    And the sub-agent "research" answers in turn:
      | turn | answer |
      | 1    | hang   |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                     |
      | 1    | text "Minutes: approved."  |
    And the sub-agent "minutes" answers only once the assistant's model has been called 3 times
    When the user requests "Drop the offers, keep the minutes"
    Then at turn 3, the assistant's model receives the following results:
      | tool                | issue   | extract |
      | core.subagent_stop  | success | stopped |
    And at turn 4, the wait returns:
      | sub-agent | ends      | extract            |
      | minutes   | succeeded | Minutes: approved. |
    And the interface is told the end of the sub-agents:
      | sub-agent | ends                     |
      | research  | stopped by the assistant |
      | minutes   | succeeded                |

  @E37-3
  Scenario: a sub-agent that fails does not stop the other one
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                              |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"]}     |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}   |
      | 2    | call core.subagent_wait {}                                                                          |
      | 3    | text "The minutes are approved; the comparison failed."                                             |
    And the sub-agent "research" answers in turn:
      | turn | answer                     |
      | 1    | failure "provider down"    |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                     |
      | 1    | text "Minutes: approved."  |
    And the sub-agent "minutes" answers only once the sub-agent "research" has ended
    When the user requests "Compare the offers and summarise the minutes"
    Then at turn 3, the wait returns:
      | sub-agent | ends      | extract            |
      | research  | failed    | model.failed       |
      | minutes   | succeeded | Minutes: approved. |
    And the interface is told the end of the sub-agents:
      | sub-agent | ends      |
      | research  | failed    |
      | minutes   | succeeded |

  @E37-3
  Scenario: two sub-agents asking for the same tool each get their own confirmation, on their own delegate call, none lost
    Given the conversation runs on "anthropic/claude"
    And the user answers each confirmation in the validation dialog, approving it
    And the assistant's model answers in turn:
      | turn | answer                                                                                             |
      | 1    | call core.delegate {"name": "minutes", "task": "File the minutes", "tools": ["notes.create"]}     |
      | 1    | call core.delegate {"name": "summary", "task": "File the summary", "tools": ["notes.create"]}     |
      | 2    | call core.subagent_wait {}                                                                         |
      | 3    | text "Both are filed."                                                                             |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                                  |
      | 1    | call notes.create {"title": "Minutes"}  |
      | 2    | text "Minutes filed."                   |
    And the sub-agent "summary" answers in turn:
      | turn | answer                                  |
      | 1    | call notes.create {"title": "Summary"}  |
      | 2    | text "Summary filed."                   |
    When the user requests "File the minutes and the summary"
    Then the validation dialog held 2 confirmations at once
    And the validation dialog showed these confirmations:
      | tool         | asked by                  | delegate call |
      | notes.create | agent > subagent:minutes  | 1             |
      | notes.create | agent > subagent:summary  | 2             |
    And the tool "notes.create" ran 2 times
    And at turn 3, the wait returns:
      | sub-agent | ends      | extract         |
      | minutes   | succeeded | Minutes filed.  |
      | summary   | succeeded | Summary filed.  |

  @E37-3
  Scenario: a sub-agent still working when the answer ends is stopped, and its delegate block keeps that state and its usage
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
    And the conversation runs on "anthropic/claude"
    And each call to "anthropic/claude" uses 1000000 input and 100000 output tokens
    And the assistant's model answers in turn:
      | turn | answer                                                                                          |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"]} |
      | 2    | text "I started the comparison."                                                                |
    And the sub-agent "research" answers in turn:
      | turn | answer             |
      | 1    | call notes.read {} |
      | 2    | hang               |
    And the assistant's model answers its turn 2 only once the sub-agent "research" is on its turn 2
    When the user requests "Compare the offers"
    Then the interface is told the end of the sub-agents:
      | sub-agent | ends                       |
      | research  | stopped, the answer ended  |
    And once the conversation is reopened, the delegate call of "research" shows the state "stopped" with the code "subagent.stopped_answer_ended"
    And once the conversation is reopened, the answer's usage line holds 1 call of the sub-agent on "anthropic/claude", tagged with the delegation

  @E37-3
  Scenario: a sub-agent's external content taints the conversation only once the assistant reads it through the wait
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                       |
      | 1    | call core.delegate {"name": "web", "task": "Search the web", "tools": ["web.search"]}       |
      | 2    | call files.write {"path": "plan.md"}                                                         |
      | 3    | call core.subagent_wait {}                                                                   |
      | 4    | call files.write {"path": "summary.md"}                                                      |
      | 5    | text "Saved."                                                                                |
    And the sub-agent "web" answers in turn:
      | turn | answer                   |
      | 1    | call web.search {}       |
      | 2    | text "The web says 42."  |
    And the assistant's model answers its turn 2 only once the sub-agent "web" has ended
    When the user requests "Search the web, then save a summary"
    Then the result of the wait reaches the assistant's model as external content
    And the validations requested are:
      | tool        | because of | asked by |
      | files.write | the taint  | agent    |
    And the user's conversation is tainted

  @E37-3
  Scenario Outline: the user chooses how many sub-agents work at once, from 1 to 8 (<number>)
    Given the user never chose the number of sub-agents at once
    When the user saves <number> sub-agents at once in the settings
    Then the settings show <number> sub-agents at once
    And the configuration file sets the sub-agents at once to <number>

    Examples:
      | number |
      | 1      |
      | 5      |
      | 8      |

  @E37-3
  Scenario Outline: a number of sub-agents at once outside 1 to 8 is refused with a code, and nothing changes (<number>)
    Given the user never chose the number of sub-agents at once
    When the user saves <number> sub-agents at once in the settings
    Then the settings refuse it with the error code "settings.invalid_subagents" and the maximum 8
    And the settings show 3 sub-agents at once
    And the configuration file does not set the sub-agents at once

    Examples:
      | number |
      | 0      |
      | 9      |
      | -1     |

  @E37-3
  Scenario: a settings file with a number of sub-agents at once out of range starts the application in safe mode
    Given a configuration file containing:
      """yaml
      version: 1
      subagents:
        max_parallel: 9
      """
    When the application loads the configuration
    Then loading reports an invalid configuration that mentions "subagents.max_parallel"
    And the application starts in safe mode

  @E37-4
  Scenario: the user cancels one of two sub-agents; the wait reports it, the other one answers, and its usage is kept
    Given the price list of the delegation, in euros per million tokens:
      | provider  | model  | input | output |
      | anthropic | claude | 3     | 15     |
      | openai    | gpt    | 1     | 2      |
    And the conversation runs on "anthropic/claude"
    And each call to "anthropic/claude" uses 1000000 input and 100000 output tokens
    And each call to "openai/gpt" uses 1000000 input and 500000 output tokens
    And the assistant's model answers in turn:
      | turn | answer                                                                                                                 |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"], "model": "openai/gpt"} |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}                     |
      | 2    | call core.subagent_wait {}                                                                                             |
      | 3    | text "The minutes are approved; you cancelled the comparison."                                                        |
    And the sub-agent "research" answers in turn:
      | turn | answer             |
      | 1    | call notes.read {} |
      | 2    | hang               |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                     |
      | 1    | text "Minutes: approved."  |
    And the sub-agent "minutes" answers only once the sub-agent "research" has ended
    When the user requests "Compare the offers and summarise the minutes" and cancels the sub-agent "research" while it works
    Then the cancel is accepted
    And the user's request ends without error
    And at turn 3, the wait returns:
      | sub-agent | ends                  | extract                    |
      | research  | cancelled by the user | subagent.cancelled_by_user |
      | minutes   | succeeded             | Minutes: approved.         |
    And the interface is told the end of the sub-agents:
      | sub-agent | ends                  |
      | research  | cancelled by the user |
      | minutes   | succeeded             |
    And once the conversation is reopened, the delegate call of "research" shows the state "stopped" with the code "subagent.cancelled_by_user"
    And once the conversation is reopened, the answer's usage line holds 1 call of the sub-agent on "openai/gpt", tagged with the delegation

  @E37-4
  Scenario: a cancel once the sub-agent has ended changes nothing
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                          |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"]} |
      | 2    | call core.subagent_wait {}                                                                      |
      | 3    | text "Here is the comparison."                                                                  |
    And the sub-agent "research" answers in turn:
      | turn | answer                      |
      | 1    | text "Offer B is cheaper."  |
    When the user requests "Compare the offers", then cancels the sub-agent "research" once the answer has ended
    Then the cancel is refused
    And the interface is told the end of the sub-agents:
      | sub-agent | ends      |
      | research  | succeeded |
    And once the conversation is reopened, the delegate call of "research" shows the state "done"

  @E37-4
  Scenario: a confirmation the cancelled sub-agent was waiting for leaves the validation dialog
    Given the conversation runs on "anthropic/claude"
    And the user leaves every confirmation in the validation dialog unanswered
    And the assistant's model answers in turn:
      | turn | answer                                                                                         |
      | 1    | call core.delegate {"name": "minutes", "task": "File the minutes", "tools": ["notes.create"]} |
      | 2    | call core.subagent_wait {}                                                                     |
      | 3    | text "You cancelled the filing."                                                               |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                                  |
      | 1    | call notes.create {"title": "Minutes"}  |
      | 2    | text "Minutes filed."                   |
    When the user requests "File the minutes" and cancels the sub-agent "minutes" while its confirmation waits
    Then the cancel is accepted
    And the validation dialog is empty
    And the tool "notes.create" ran 0 times
    And at turn 3, the wait returns:
      | sub-agent | ends                  | extract                    |
      | minutes   | cancelled by the user | subagent.cancelled_by_user |

  @E37-4
  Scenario: the interface is told each step of a sub-agent by its delegate call, never its arguments
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                    |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read", "web.search"]} |
      | 2    | call core.subagent_wait {}                                                                                |
      | 3    | text "Here is the comparison."                                                                            |
    And the sub-agent "research" answers in turn:
      | turn | answer                                   |
      | 1    | call notes.read {"query": "offer prices"} |
      | 2    | call web.search {"query": "offer prices"} |
      | 3    | text "Offer B is cheaper."               |
    When the user requests "Compare the offers"
    Then the interface is told the steps of "research", in order:
      | tool       |
      | notes.read |
      | (returned) |
      | web.search |
      | (returned) |
    And no step of a sub-agent carries more than its delegate call, its name and its tool

  @E37-4
  Scenario: each delegate call names the model its sub-agent runs on, the conversation's when none was named
    Given the conversation runs on "anthropic/claude"
    And the assistant's model answers in turn:
      | turn | answer                                                                                                              |
      | 1    | call core.delegate {"name": "research", "task": "Compare the offers", "tools": ["notes.read"], "model": "openai/gpt"} |
      | 1    | call core.delegate {"name": "minutes", "task": "Summarise the minutes", "tools": ["notes.read"]}                    |
      | 2    | call core.subagent_wait {}                                                                                          |
      | 3    | text "Done."                                                                                                        |
    And the sub-agent "research" answers in turn:
      | turn | answer                      |
      | 1    | text "Offer B is cheaper."  |
    And the sub-agent "minutes" answers in turn:
      | turn | answer                     |
      | 1    | text "Minutes: approved."  |
    When the user requests "Compare the offers and summarise the minutes"
    Then the delegate calls show the models, as they start and once the conversation is reopened:
      | sub-agent | model            |
      | research  | openai/gpt       |
      | minutes   | anthropic/claude |
