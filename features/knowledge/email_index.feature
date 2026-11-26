# language: en
@E24-3
Feature: Email indexing on IMAP accounts
  An email source of a scope names an account and, optionally, the folders,
  senders or domains (@example.test) to include and to exclude, and a since
  date (ADR 0068). Each pass of the indexer lists the mail ids in the
  source's window (folders × since), keeps those the rules keep, and reads
  and embeds each new one, so knowledge.search finds a mail by its content.
  A mail the rules leave out is never read nor embedded.

  The indexed text is the header block and the text of the body: an HTML
  body is turned into text; quoted replies and what follows a "-- "
  signature delimiter are not indexed. Each mail is stored as soon as it is
  embedded, so a pass stopped half-way resumes without duplicates. A failing
  account does not fail the pass: its indexed mail is held and its error
  code is in the progress, per account. Gmail, Outlook and mail-app accounts
  are reported as not indexable yet.

  The scenarios run the real indexer, the real SQLite index, the email
  module's feed and the real IMAP adapter against an in-memory IMAP server
  on loopback, with the deterministic fake embedder: never the network.

  Background:
    Given the IMAP account "work" of "alice@work.test" holds the mails:
      | folder  | from                          | subject         | date                 | body                              |
      | INBOX   | Bob <bob@example.test>        | Budget review   | 2026-03-10T09:00:00Z | The pelican budget is approved.   |
      | Archive | Carol <carol@example.test>    | Old offsite     | 2026-03-12T09:00:00Z | The walrus offsite is archived.   |
      | INBOX   | Dave <dave@example.test>      | Last year plans | 2025-06-15T09:00:00Z | The narwhal plan of last year.    |
      | INBOX   | Letters <letter@news.example> | Weekly letter   | 2026-03-11T09:00:00Z | The flamingo newsletter of March. |
    And the default scope holds the mail of the account "work" with the rules:
      | rule    | dimension | value         |
      | include | folder    | INBOX         |
      | include | since     | 2026-01-01    |
      | exclude | sender    | @news.example |

  Scenario: only the mail the source keeps is embedded, and it is found by a word of its body
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
    And a knowledge search for "pelican" finds the mail "Budget review"
    And the embedder never received any of the texts:
      | walrus   |
      | narwhal  |
      | flamingo |
    And the pass ended idle, with no failure

  Scenario: an HTML mail is indexed as its text
    Given the INBOX of "work" also holds the message "heron-report.eml"
    When the indexer indexes the mail
    Then a knowledge search for "heron" finds the mail "Heron report"
    And the embedder never received any of the texts:
      | <b>   |
      | <p>   |
      | </p>  |

  Scenario: quoted replies and signatures are not indexed, a quoted paragraph is indexed once
    Given the INBOX of "work" also holds the message "reply-quoted.eml"
    And the INBOX of "work" also holds the message "reply-gmail-quote.eml"
    And the INBOX of "work" also holds the message "reply-outlook.eml"
    When the indexer indexes the mail
    Then a knowledge search for "ship" finds the mail "Re: Budget review"
    And a knowledge search for "kickoff" finds the mail "Re: Budget review, kickoff"
    And a knowledge search for "treasurer" finds the mail "RE: Budget review, noted"
    And the embedder received the text "The pelican budget is approved" exactly once
    And the embedder never received any of the texts:
      | 555-0199 |

  Scenario: a pass stopped half-way resumes without embedding a mail twice
    Given the INBOX of "work" also holds the mails:
      | from                       | subject     | date                 | body                              |
      | Frank <frank@example.test> | Team lunch  | 2026-03-13T12:00:00Z | The otter lunch is on Friday.     |
      | Grace <grace@example.test> | Server move | 2026-03-14T12:00:00Z | The badger servers move in April. |
    And the indexing pass was stopped while it embedded its second mail
    When Kleia restarts and the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Server move   |
      | Team lunch    |
    And the embedder received each of these mails exactly once:
      | Budget review |
      | Server move   |
      | Team lunch    |

  Scenario: an account whose server refuses the login does not fail the pass, and its indexed mail is held
    Given the IMAP account "home" of "alice@home.test" holds the mails:
      | folder | from                  | subject      | date                 | body                          |
      | INBOX  | Mum <mum@family.test> | Sunday lunch | 2026-03-08T10:00:00Z | The hedgehog cake for Sunday. |
    And the default scope also holds the mail of the account "home"
    And the indexer indexed the mail
    And the server of "home" now refuses its login
    And the INBOX of "work" also holds the mails:
      | from                       | subject    | date                 | body                          |
      | Frank <frank@example.test> | Team lunch | 2026-03-13T12:00:00Z | The otter lunch is on Friday. |
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Sunday lunch  |
      | Team lunch    |
    And the pass ended idle, with the failures:
      | kind  | account | code              |
      | email | home    | email.auth_failed |

  Scenario: Gmail, Outlook and mail-app accounts are reported not indexable yet, the pass goes on
    Given the email accounts "perso" (Gmail), "office" (Outlook), "mac" (Apple Mail) and "desk" (classic Outlook) are configured
    And the default scope also holds the mail of the accounts "perso", "office", "mac" and "desk"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
    And the pass ended idle, with the failures:
      | kind  | account | code                       |
      | email | desk    | email.indexing_unsupported |
      | email | mac     | email.indexing_unsupported |
      | email | office  | email.indexing_unsupported |
      | email | perso   | email.indexing_unsupported |

  Scenario: a mail deleted from the mailbox is forgotten at the next pass
    Given the indexer indexed the mail
    And the mail "Budget review" was deleted from the INBOX of "work"
    When the indexer indexes the mail
    Then the index holds no mail
    And a knowledge search for "pelican" finds no mail
