# language: en
@E24-5
Feature: Opening an email search result
  An email passage that knowledge.search returns comes with the account it
  is from and its source: the message reference email.read takes (ADR 0068
  § Opening a result). The model opens the mail with email.read and that
  source, and the mail is read live from the provider: there is no local
  copy. A mail deleted on the server since the last pass is reported by
  email.read with the code email.message_not_found; email.read stays
  read-only, and only the next indexing pass drops its passages. Email
  passages are untrusted content, as file passages: a turn that receives
  one is tainted.

  The scenarios run the real indexer, the real SQLite index and the real
  IMAP adapter against an in-memory IMAP server on loopback, with the
  deterministic fake embedder; knowledge.search and email.read are wrapped
  by the real security core and called by a scripted model: never the
  network.

  Background:
    Given the IMAP account "work" of "alice@work.test" holds the mails:
      | folder | from                   | subject       | date                 | body                            |
      | INBOX  | Bob <bob@example.test> | Budget review | 2026-03-10T09:00:00Z | The pelican budget is approved. |
    And the default scope also holds the mail of the account "work"
    And the indexer indexed the mail

  Scenario: an email result carries its account and its source, and email.read opens it from the server
    Given the model searches the knowledge for "pelican", then reads the first passage's source with email.read
    When the user asks Kleia about their mail "What did Bob say about the budget?"
    Then the result view receives an email passage from the account "work" for "pelican"
    And the call to "email.read" succeeds, with the source of that passage
    And the model reads the mail "Budget review" from "Bob <bob@example.test>" with its body

  Scenario: a mail deleted on the server is reported by email.read, and stays indexed until the next pass
    Given the mail "Budget review" was deleted from the INBOX of "work"
    And the model searches the knowledge for "pelican", then reads the first passage's source with email.read
    When the user asks Kleia about their mail "What did Bob say about the budget?"
    Then the call to "email.read" fails with the code "email.message_not_found"
    And the index still holds the passages of that mail

  Scenario: after the next pass, the deleted mail is no longer a search result
    Given the mail "Budget review" was deleted from the INBOX of "work"
    And the indexer indexed the mail
    And the model searches the knowledge for "pelican", then answers "Nothing about it."
    When the user asks Kleia about their mail "What did Bob say about the budget?"
    Then the model receives no email passage

  Scenario: a turn that receives an email passage is tainted
    Given the model searches the knowledge for "pelican", then answers "Bob approved it."
    When the user asks Kleia about their mail "What did Bob say about the budget?"
    Then the result view receives an email passage from the account "work" for "pelican"
    And the conversation is tainted by the email passage
