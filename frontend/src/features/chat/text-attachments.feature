# language: en
@E17-9
Feature: Text files on their chip and card
  A text, code or data file is read by every model: its chip shows its
  size and its lines, and it can be sent to a model that reads no images.
  Above the text budget, its chip says so and offers three choices,
  reachable from the keyboard and named after the file: "Send truncated",
  "Summarize" and "Remove". Sending waits for the choice, which shows on
  the chip, then on the card of the sent message. Summarize first shows
  its estimate (the model that summarizes, the input tokens, and the cost
  of a priced remote model) for the user to confirm, then its progress,
  with Cancel.

  Scenario: a text file is sent to a model that reads no images
    Given an open conversation whose model reads no images
    When I attach "notes.md", a text of 1200 bytes and 2 lines
    Then the chip "notes.md" shows "1.2 kB · 2 lines" and no warning
    And "Send" is enabled

  Scenario: a text over the budget offers three choices, and blocks sending until one is made
    Given an open conversation whose model reads no images
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    Then the chip "server.log" reads "Too long to send whole (limit: 200 kB)"
    And the chip "server.log" offers "Send truncated: server.log", "Summarize: server.log" and "Remove server.log", in that order, from the keyboard
    And "Send" is disabled, with the hint "Choose how to send the files that are too long."

  Scenario: Send truncated shows on the chip, then on the card of the sent message
    Given an open conversation whose model reads no images
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Send truncated: server.log"
    Then the chip "server.log" reads "Truncated to 2,000 lines"
    And "Send" is enabled
    When I click "Send"
    Then the message is sent with "server.log" and the choice "truncate"
    And the card of "server.log" in the thread reads "Truncated to 2,000 lines"

  Scenario: Summarize shows its estimate and its progress, can be cancelled, then is sent
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the remote model "claude-sonnet-5-5", at 8 euro cents
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Summarize: server.log"
    Then the chip "server.log" reads "About 12,054 input tokens with claude-sonnet-5-5 (anthropic), about €0.08"
    And "Send" is disabled
    When I confirm with "Summarize: server.log"
    And the summary of "server.log" reaches step 3 of 8
    Then the chip "server.log" shows the progress "Summarizing… 3/8"
    And the attachments announce "server.log: Summarizing… 3/8"
    When I cancel with "Cancel: server.log"
    Then the summary of "server.log" is cancelled
    When the backend tells the summary of "server.log" was cancelled
    Then the chip "server.log" offers "Send truncated: server.log", "Summarize: server.log" and "Remove server.log", in that order, from the keyboard
    When I summarize again and confirm with "Summarize: server.log"
    And the summary of "server.log" is done from 8 chunks
    Then the chip "server.log" says "Summarized"
    When I click "Send"
    Then the message is sent with "server.log" and the choice "summary"
    And the card of "server.log" in the thread reads "Summarized"

  Scenario: a local model summarizes for free
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the local model "llama3.2"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Summarize: server.log"
    Then the chip "server.log" reads "About 12,054 input tokens with llama3.2 (ollama), free (local model)"

  Scenario: a failed summary shows its code, and the choices again
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the local model "llama3.2"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Summarize: server.log"
    And I confirm with "Summarize: server.log"
    And the summary of "server.log" fails with "attachment.summary_failed"
    Then the chip "server.log" alerts "“server.log” couldn’t be summarized. Try again, or send it truncated."
    And the chip "server.log" offers "Send truncated: server.log", "Summarize: server.log" and "Remove server.log", in that order, from the keyboard

  Scenario: Remove, among the choices, frees the file
    Given an open conversation whose model reads no images
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Remove server.log"
    Then "server.log" is freed
    And the composer shows no attachment

  Scenario: a send refused over the model's budget gives the chip its choices
    Given an open conversation whose model reads no images
    When I attach "notes.md", a text of 3000 bytes and 300 lines
    And I click "Send", and the send is refused as "notes.md" over the budget of 1024 bytes, 102 of its 300 lines fitting
    Then the chip "notes.md" offers "Send truncated: notes.md", "Summarize: notes.md" and "Remove notes.md", in that order, from the keyboard
    When I choose "Send truncated: notes.md"
    Then the chip "notes.md" reads "Truncated to 102 lines"

  Scenario: the cards of a reopened conversation say how their texts were sent
    Given an open conversation holding "server.log" of 48213 lines sent truncated to 2000, and "notes.md" sent summarized
    Then the card of "server.log" in the thread reads "48,213 lines" and "Truncated to 2,000 lines"
    And the card of "notes.md" in the thread reads "Summarized"

  Scenario: the choices are translated
    Given an open conversation whose model reads no images, in "fr"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    Then the chip "server.log" offers "Envoyer tronqué : server.log", "Résumer : server.log" and "Retirer server.log", in that order, from the keyboard
    And the chip "server.log" shows the buttons "Envoyer tronqué", "Résumer" and "Retirer"
    When I choose "Envoyer tronqué : server.log"
    Then the chip "server.log" reads "Tronqué à 2 000 lignes"

  Scenario: the focus follows the steps of the choice
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the local model "llama3.2"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I press Enter on "Summarize: server.log"
    Then the focus moves to "Summarize: server.log", the confirmation
    When I press Enter on it
    Then the focus moves to "Cancel: server.log"
    When the summary of "server.log" is done from 8 chunks
    Then the focus lands on "Remove server.log", the chip's own Remove

  Scenario: a remote model missing from the price grid has an unknown cost
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the unpriced remote model "mystery-1"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Summarize: server.log"
    Then the chip "server.log" reads "About 12,054 input tokens with mystery-1 (openrouter), cost unknown (not in the price grid)"

  Scenario: when the local model fails, the user may retry with the conversation's model, at its own estimate
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the local model "llama3.2", or at 8 euro cents with "claude-sonnet-5-5"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Summarize: server.log"
    And I confirm with "Summarize: server.log"
    And the summary of "server.log" fails with "attachment.summary_failed"
    Then the chip "server.log" offers "Summarize with claude-sonnet-5-5: server.log"
    When I choose "Summarize with claude-sonnet-5-5: server.log"
    Then the chip "server.log" reads "About 12,054 input tokens with claude-sonnet-5-5 (anthropic), about €0.08"
    When I confirm with "Summarize: server.log"
    Then the summary is made by the conversation's model

  Scenario: opening another conversation cancels a summary being made
    Given an open conversation whose model reads no images
    And summarizing costs 12054 input tokens with the local model "llama3.2"
    When I attach "server.log", a text of 48213 lines over the budget of 204800 bytes, 2000 of which fit
    And I choose "Summarize: server.log"
    And I confirm with "Summarize: server.log"
    And I open another conversation
    Then the summary of "server.log" is cancelled
    And "server.log" is freed
