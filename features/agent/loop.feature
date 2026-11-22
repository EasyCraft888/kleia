# language: en
Feature: Agent loop
  For each user message, the agent calls the model, runs the tools it asks
  for through the core's registry, sends their results back to it, and starts
  again until its final answer. A refusal is a result like any other. The
  loop is bounded and the user can interrupt it at any time.

  Background:
    Given a rule "files.*" at level "auto"
    And a read-only tool "files.list"
    And the tool "files.list" responds "a.md, b.md"
    And a read-only tool "files.read"
    And the tool "files.read" responds "Shopping list: bread, milk."
    And a side-effect tool "files.delete"

  @E3-2
  Scenario: a user message produces an answer, added to the history
    Given the model answers in turn:
      | turn | answer                  |
      | 1    | text "Hello, "          |
      | 1    | text "what can I do?"   |
    When the user writes "Hello"
    Then the assistant answers "Hello, what can I do?"
    And the conversation history contains, in order:
      | author    | origin | content               |
      | user      | user   | Hello                 |
      | assistant | model  | Hello, what can I do? |

  @E3-3
  Scenario: several tool calls in a turn are run and their results fed back
    Given the model answers in turn:
      | turn | answer                           |
      | 1    | text "Let me look."              |
      | 1    | call files.list                  |
      | 1    | call files.read {"path":"a.md"}  |
      | 2    | text "a.md holds a list."        |
    When the user writes "What does a.md hold?"
    Then the steps run in order:
      | run of files.list |
      | journal           |
      | run of files.read |
      | journal           |
    And the tool "files.read" is run with {"path":"a.md"}
    And at turn 2, the model receives the following results:
      | tool       | outcome | content       |
      | files.list | success | a.md, b.md    |
      | files.read | success | Shopping list |
    And the assistant answers "a.md holds a list."
    And the conversation history contains, in order:
      | author    | origin | content                                          |
      | user      | user   | What does a.md hold?                             |
      | assistant | model  | Let me look. + call files.list + call files.read |
      | tool      | tool   | a.md, b.md + Shopping list: bread, milk.         |
      | assistant | model  | a.md holds a list.                               |

  @E3-3
  Scenario: a forbidden tool is reported to the model without stopping the loop
    Given a rule "files.delete" at level "forbidden"
    And the model answers in turn:
      | turn | answer                             |
      | 1    | call files.delete {"path":"a.md"}  |
      | 2    | text "I am not allowed to do it."  |
    When the user writes "Delete a.md"
    Then at turn 2, the model receives the following results:
      | tool         | outcome | content                                         |
      | files.delete | error   | interdit par la configuration de l'utilisateur |
    And the tool "files.delete" is not run
    And the assistant answers "I am not allowed to do it."

  @E3-3
  Scenario: a refusal by the user is sent back to the model without stopping the loop
    Given a rule "files.delete" at level "confirm"
    And the user refuses with the note "keep it, it is still useful"
    And the model answers in turn:
      | turn | answer                            |
      | 1    | call files.delete {"path":"a.md"} |
      | 1    | call files.read {"path":"a.md"}   |
      | 2    | text "So I keep it."              |
    When the user writes "Read a.md then delete it"
    Then at turn 2, the model receives the following results:
      | tool         | outcome | content                     |
      | files.delete | error   | keep it, it is still useful |
      | files.read   | success | Shopping list               |
    And the tool "files.delete" is not run
    And the assistant answers "So I keep it."

  @E3-4
  Scenario Outline: the loop stops at the turn limit with a clear message
    Given the model requests "files.list" at every turn, without ever concluding
    And the maximum number of turns is <limit>
    When the user writes "Tidy up my files"
    Then the request stops with the message "<calls> tours sans réponse finale du modèle"
    And the request stops with the message "interrompue pour éviter une boucle infinie"
    And the model was called <calls> times
    And the tool "files.list" was run <calls> times

    Examples:
      | limit           | calls |
      | 3               | 3     |
      | the default one | 20    |

  @E3-4
  Scenario: cancellation interrupts the call to the model
    Given the model answers in turn:
      | turn | answer              |
      | 1    | text "I am thinking" |
      | 1    | hang                |
    When the user writes "Write a novel" then cancels during the model's answer
    Then the request is cancelled
    And the model was called 1 time
    And the conversation history contains, in order:
      | author | origin | content       |
      | user   | user   | Write a novel |

  @E3-4
  Scenario: cancellation interrupts the running tool
    Given the tool "files.read" works until cancellation
    And the model answers in turn:
      | turn | answer                          |
      | 1    | call files.read {"path":"a.md"} |
      | 1    | call files.list                 |
      | 2    | text "Never sent."              |
    When the user writes "Read a.md" then cancels during the tool's run
    Then the request is cancelled
    And the run of "files.read" ends with "cancelled"
    And the journal records the call with the decision "auto" and the outcome "cancelled"
    And the tool "files.list" is not run
    And the model was called 1 time

  @E3-5
  Scenario: every message carries its origin and an untrusted result taints the conversation for good
    Given a read-only tool "email.read" whose output is untrusted
    And a rule "email.*" at level "auto"
    And the tool "email.read" responds "Paul: please find the minutes attached."
    And a side-effect tool "files.write"
    And the user approves
    And the model answers in turn:
      | turn | answer                                |
      | 1    | call email.read                       |
      | 2    | text "Paul is sending the minutes."   |
      | 3    | call files.write {"path":"notes.md"}  |
      | 4    | text "Noted."                         |
    When the user writes "Read my emails"
    And the user writes "Note it down"
    Then the conversation is marked tainted
    And a validation is requested because of the taint
    And the conversation history contains, in order:
      | author    | origin   | content                                  |
      | user      | user     | Read my emails                           |
      | assistant | model    | call email.read                          |
      | tool      | external | Paul: please find the minutes attached.  |
      | assistant | model    | Paul is sending the minutes.             |
      | user      | user     | Note it down                             |
      | assistant | model    | call files.write                         |
      | tool      | tool     | ok                                       |
      | assistant | model    | Noted.                                   |
