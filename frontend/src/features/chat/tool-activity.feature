# language: en
@F1-8
Feature: Readable tool activity
  Each tool call reads, in the thread, as an action: a verb and its object,
  "Sent email · Q3 quote". The verb says whether the action is done; a
  refused, failed or stopped call keeps the verb of the action it was about
  to do and says so. A tool Kleia does not know reads "Used tool <name>",
  with no object. The object comes from the model: it is always shown as the
  plain text it is, never as a link or formatting. The tool's name, its raw
  arguments and its result stay in the details of the action. The text of an
  answer and its actions are shown in the order they happened. A model that
  cannot use tools gets a notice in the thread, which links to the settings
  of the models.

  Scenario: a call reads as a verb and its object
    Given the conversation is open, with the details shown
    When the assistant calls "email.send" on "Q3 quote", which succeeds
    Then the thread shows the action "Sent email · Q3 quote"

  Scenario: a refused call reads as the action it was about to do, refused
    Given the conversation is open, with the details shown
    When the assistant calls "email.send" on "Q3 quote", which is refused
    Then the thread shows the action "Sending email · Q3 quote — refused"
    And the action reads "Refused"

  Scenario: a failed call reads as the action it was about to do, failed
    Given the conversation is open, with the details shown
    When the assistant calls "files.read" on "notes/q3.md", which fails with the code "tool.failed"
    Then the thread shows the action "Reading file · notes/q3.md — failed"
    And the action reads "Error"

  Scenario: a tool Kleia does not know reads by its name, with no object
    Given the conversation is open, with the details shown
    When the assistant calls "github.search_issues" on "Q3 quote", a tool Kleia does not know, which succeeds
    Then the thread shows the action "Used tool github.search_issues"
    And the action shows no "Q3 quote"

  Scenario: an object is shown as the plain text it is, never as a link or formatting
    Given the conversation is open, with the details shown
    When the assistant calls "email.send" on "<b>[Q3 quote](https://example.com/pay)</b>", which succeeds
    Then the thread shows the action "Sent email · <b>[Q3 quote](https://example.com/pay)</b>"
    And the conversation holds no link

  Scenario: the details of an action show the tool, its raw arguments and its result
    Given the conversation is open, with the details shown
    And the assistant called "email.send" on "Q3 quote", which succeeded with the result "Sent to claire@example.com."
    When I open the details of the action "Sent email · Q3 quote"
    Then the details show the tool "email.send"
    And the details show the argument "subject" = "Q3 quote"
    And the details show the result "Sent to claire@example.com."

  Scenario: reopened, an answer shows its text and its actions in the order they happened
    Given a saved answer that wrote "Let me send it.", sent the email "Q3 quote", then wrote "Done, Claire has it."
    When the conversation is open, with the details shown
    Then the answer reads "Let me send it.", then the action "Sent email · Q3 quote", then "Done, Claire has it."

  Scenario: a model that cannot use tools gets a notice linking to the settings of the models
    Given the conversation is open, with the details shown
    When the model "qwen3-8b" turns out unable to use tools
    Then the thread reads "qwen3-8b can’t use tools: this answer comes without notes, files, emails or any other action."
    When I click "Open Settings › Providers and models"
    Then the settings open on "providers"

  Scenario: the actions are translated
    Given the conversation is open in French, with the details shown
    When the assistant calls "email.send" on "Devis T3", which succeeds
    Then the thread shows the action "E-mail envoyé · Devis T3"
