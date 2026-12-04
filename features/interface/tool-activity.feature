# language: en
Feature: Readable tool activity
  Each tool call reads, in the thread, as an action: a verb and its object
  ("Sent email · Q3 quote"). A built-in tool declares, in its registry entry
  and never in what the model is offered, which of its arguments is its
  object. With the start of each call, the interface is told whether Kleia
  knows the tool and the object of the call: one line of plain text, cut to
  80 characters. A tool Kleia does not know (an MCP server, a plugin, the
  toolkit) carries no object, and reads by its name.

  A reopened conversation reads the same, even once the module of a tool is
  switched off, and shows the text and the calls of an answer in the order
  they happened. The object is derived again on reopening, never saved.

  A model that cannot use tools answers without them, and the thread gets a
  notice naming it.

  Background:
    Given a rule "email.*" at level "auto"
    And a rule "github.*" at level "auto"
    And a side-effect tool "email.send"
    And the tool "email.send" reads its argument "subject" as its object
    And the tool "email.send" responds "Sent to claire@example.com."
    And a tool "github.search_issues" Kleia does not know

  @F1-8
  Scenario: a call to a built-in tool tells its object, a call to a tool Kleia does not know tells none
    Given the model answers in turn:
      | turn | answer                                                                                |
      | 1    | call github.search_issues {"query":"Q3 quote"}                                        |
      | 1    | call email.send {"to":"claire@example.com","subject":"Q3 quote","body":"Here it is."} |
      | 2    | text "Sent."                                                                          |
    When the user sends "Send the Q3 quote to Claire" in the conversation
    Then the interface was told that the call to "email.send" started on the object "Q3 quote"
    And the interface was told that the call to "github.search_issues" started, as a tool Kleia does not know

  @F1-8
  Scenario: an object longer than 80 characters is cut
    Given the model calls "email.send" with the subject "é" written 120 times, then answers "Sent."
    When the user sends "Send the quote to Claire" in the conversation
    Then the interface was told that the call to "email.send" started on the object "é" written 80 times, then "…"

  @F1-8
  Scenario: reopened, an answer shows its text and its calls in the order they happened
    Given the model answers in turn:
      | turn | answer                                                            |
      | 1    | text "Let me find the quote."                                     |
      | 1    | call github.search_issues {"query":"Q3 quote"}                    |
      | 2    | text "Found it, sending it."                                      |
      | 2    | call email.send {"to":"claire@example.com","subject":"Q3 quote"}  |
      | 3    | text "Done, Claire has it."                                       |
    And the user sent "Send the Q3 quote to Claire" in the conversation
    When the user reopens the conversation
    Then the answer shows, in order:
      | part | content                                          |
      | text | Let me find the quote.                           |
      | tool | github.search_issues, a tool Kleia does not know |
      | text | Found it, sending it.                            |
      | tool | email.send, on "Q3 quote"                        |
      | text | Done, Claire has it.                             |

  @F1-8
  Scenario: a call still reads as an action once the module of its tool is switched off
    Given the model answers in turn:
      | turn | answer                                                           |
      | 1    | call email.send {"to":"claire@example.com","subject":"Q3 quote"} |
      | 2    | text "Sent."                                                     |
    And the user sent "Send the Q3 quote to Claire" in the conversation
    And Kleia was restarted with the module "email" switched off
    When the user reopens the conversation
    Then the answer shows, in order:
      | part | content                   |
      | tool | email.send, on "Q3 quote" |
      | text | Sent.                     |

  @F1-8
  Scenario: a model that cannot use tools answers without them, and the thread gets a notice naming it
    Given the conversation talks to the model "claude-opus-5-5", which cannot use tools
    And the model answers in turn:
      | turn | answer                   |
      | 1    | text "Here is a draft."  |
    When the user sends "Send the Q3 quote to Claire" in the conversation
    Then the interface was told the notice "agent.tools_unavailable model=claude-opus-5-5"
    And the saved conversation contains, in order:
      | author    | origin | content                     |
      | user      | user   | Send the Q3 quote to Claire |
      | assistant | model  | Here is a draft.            |
