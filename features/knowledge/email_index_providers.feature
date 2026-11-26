# language: en
@E24-8
Feature: Email indexing on Gmail and Outlook accounts
  Gmail and Outlook (Microsoft Graph) accounts are indexed like IMAP ones
  (ADR 0068): each pass lists, through the provider's API, the mail ids in
  each email source's window (its labels or folders × its since date), with
  their labels or folders, sender and date, and diffs them against the
  index. A Gmail label is a folder, named as Gmail shows it: a message under
  several labels is one indexed mail carrying all of them, and an include or
  exclude on a label behaves as on an IMAP folder. A mail deleted, or no
  longer under a kept label or folder, is forgotten at the next pass; a mail
  whose labels or folder changed is indexed again, never twice. Outlook ids
  are Graph's immutable ids, so an Outlook mail moved between two kept
  folders keeps its reference. Both providers list their labels or folders
  for the settings' "Add emails".

  The scenarios run the real indexer, the real SQLite index, the email
  module's feed and the real Gmail and Outlook adapters against fake Gmail
  and Graph APIs on loopback, which answer in pages and refuse anything that
  would change a mailbox, with the deterministic fake embedder: never the
  network.

  Background:
    Given the Gmail mailbox "perso" of "alice@gmail.test" holds the mails:
      | labels      | from                       | subject         | date                 | body                                |
      | INBOX, Work | Bob <bob@example.test>     | Quarterly plan  | 2026-03-10T09:00:00Z | The pelican plan for the quarter.   |
      | INBOX       | Carol <carol@example.test> | Lunch on Friday | 2026-03-11T12:00:00Z | The walrus sandwich place at noon.  |
      | INBOX       | Dave <dave@example.test>   | Last year trip  | 2025-06-15T09:00:00Z | The narwhal trip of last year.      |
      | Travel      | Eve <eve@example.test>     | Train tickets   | 2026-03-12T08:00:00Z | The heron train leaves at nine.     |
    And the Outlook mailbox "office" of "alice@outlook.test" holds the mails:
      | folder         | from                       | subject       | date                 | body                                  |
      | Inbox          | Frank <frank@example.test> | Board minutes | 2026-03-09T10:00:00Z | The otter board approved the budget.  |
      | Inbox          | Grace <grace@example.test> | Roadmap draft | 2026-03-13T10:00:00Z | The badger roadmap for the spring.    |
      | Inbox          | Heidi <heidi@example.test> | Old contract  | 2025-02-01T10:00:00Z | The lynx contract of the last year.   |
      | Projects       | Ivan <ivan@example.test>   | Kickoff       | 2026-03-14T10:00:00Z | The beaver kickoff is on Monday.      |
      | Projects/Kleia | Judy <judy@example.test>   | Sprint notes  | 2026-03-15T10:00:00Z | The marmot sprint ends on Thursday.   |

  Scenario: a Gmail message under two labels is indexed once with both, and a source including or excluding a label finds it or not
    Given the scope "Work" keeps the mail of "perso" with the rules:
      | rule    | dimension | value |
      | include | folder    | Work  |
    And the scope "Personal" keeps the mail of "perso" with the rules:
      | rule    | dimension | value |
      | include | folder    | INBOX |
      | exclude | folder    | Work  |
    When the indexer runs a pass over the mail
    Then the index holds exactly these mails, with their folders:
      | subject         | folders     |
      | Last year trip  | INBOX       |
      | Lunch on Friday | INBOX       |
      | Quarterly plan  | INBOX, Work |
    And the embedder embedded the mail "Quarterly plan" once
    And a knowledge search for "pelican" in the scope "Work" finds the mail "Quarterly plan"
    And a knowledge search for "pelican" in the scope "Personal" does not find the mail "Quarterly plan"
    And a knowledge search for "walrus" in the scope "Personal" finds the mail "Lunch on Friday"

  Scenario: a Gmail source naming no label lists every label since its date, and a mail under an excluded label is never read
    Given the scope "Mail" keeps the mail of "perso" with the rules:
      | rule    | dimension | value      |
      | include | since     | 2026-01-01 |
      | exclude | folder    | Work       |
    When the indexer runs a pass over the mail
    Then the index holds exactly these mails, with their folders:
      | subject         | folders |
      | Lunch on Friday | INBOX   |
      | Train tickets   | Travel  |
    And the embedder never embedded any of the mails:
      | Quarterly plan |
      | Last year trip |

  Scenario: removing a Gmail label indexes the mail again with its new labels, without a duplicate
    Given the scope "Work" keeps the mail of "perso" with the rules:
      | rule    | dimension | value |
      | include | folder    | Work  |
    And the scope "Personal" keeps the mail of "perso" with the rules:
      | rule    | dimension | value |
      | include | folder    | INBOX |
      | exclude | folder    | Work  |
    And the indexer ran a pass over the mail
    And the label "Work" was removed from the Gmail mail "Quarterly plan"
    When the indexer runs a pass over the mail
    Then the index holds exactly these mails, with their folders:
      | subject         | folders |
      | Last year trip  | INBOX   |
      | Lunch on Friday | INBOX   |
      | Quarterly plan  | INBOX   |
    And the embedder embedded the mail "Quarterly plan" twice
    And a knowledge search for "pelican" in the scope "Work" does not find the mail "Quarterly plan"
    And a knowledge search for "pelican" in the scope "Personal" finds the mail "Quarterly plan"

  Scenario: a Gmail mail and an Outlook mail deleted from their mailboxes are forgotten at the next pass
    Given the scope "Mail" keeps the mail of "perso" with the rules:
      | rule    | dimension | value      |
      | include | folder    | INBOX      |
      | include | since     | 2026-01-01 |
    And the scope "Mail" keeps the mail of "office" with the rules:
      | rule    | dimension | value      |
      | include | folder    | Inbox      |
      | include | since     | 2026-01-01 |
    And the indexer ran a pass over the mail
    And the Gmail mail "Lunch on Friday" was deleted
    And the Outlook mail "Board minutes" was deleted
    When the indexer runs a pass over the mail
    Then the index holds exactly these mails, with their folders:
      | subject        | folders     |
      | Quarterly plan | INBOX, Work |
      | Roadmap draft  | INBOX       |
    And a knowledge search for "walrus" in the scope "Mail" does not find the mail "Lunch on Friday"
    And a knowledge search for "otter" in the scope "Mail" does not find the mail "Board minutes"
    And the pass reported no failure for any account

  Scenario: an Outlook mail moved between two kept folders keeps its reference, and its folder follows
    Given the scope "Mail" keeps the mail of "office" with the rules:
      | rule    | dimension | value      |
      | include | folder    | Inbox      |
      | include | folder    | Projects   |
      | include | since     | 2026-01-01 |
    And the indexer ran a pass over the mail
    And the Outlook mail "Roadmap draft" was moved to the folder "Projects"
    When the indexer runs a pass over the mail
    Then the index holds exactly these mails, with their folders:
      | subject       | folders  |
      | Board minutes | INBOX    |
      | Kickoff       | Projects |
      | Roadmap draft | Projects |
    And the mail "Roadmap draft" kept its reference in the index
    And the embedder never embedded any of the mails:
      | Old contract |

  Scenario: Gmail labels and Outlook folders, child folders included, are offered to the settings
    When the settings ask the accounts "perso" and "office" for their folders
    Then the account "perso" offers, among its folders:
      | INBOX  |
      | SENT   |
      | SPAM   |
      | TRASH  |
      | Travel |
      | Work   |
    And the account "office" offers, among its folders:
      | Archive        |
      | INBOX          |
      | Projects       |
      | Projects/Kleia |
