# language: en
@E24-4
Feature: The email index follows the mailbox and the rules
  The index follows the mailbox (ADR 0068 § Sync): no cursor is stored, each
  pass lists the mail ids the sources keep and diffs them against the index.
  A mail no source lists any more — deleted, moved to a folder no source
  keeps, left out by a narrower rule, on an account removed from the
  settings, or kept only by a source removed from its scope — is forgotten,
  so a search no longer finds it. A source that names no folder lists every
  folder but the trash and the spam the server marks (RFC 6154), so a mail
  deleted in a client, moved to the trash, is forgotten too. A mail that
  becomes kept is read and
  embedded. An IMAP mail whose UID changes (a move, a UIDVALIDITY change of
  its folder) is a new reference: the old one is forgotten, the new one
  embedded, never both. A mail whose listing did not change is never
  embedded again. An account that only fails keeps its indexed mail.

  "The last pass" is the pass of the scenario's When; what the embedder
  received is counted from its start.

  The scenarios run the real indexer, the real SQLite index, the email
  module's feed and the real IMAP adapter against an in-memory IMAP server
  on loopback, with the deterministic fake embedder: never the network.

  Background:
    Given the IMAP account "work" of "alice@work.test" holds the mails:
      | folder   | from                       | subject         | date                 | body                             |
      | INBOX    | Bob <bob@example.test>     | Budget review   | 2026-03-10T09:00:00Z | The pelican budget is approved.  |
      | INBOX    | Carol <carol@partner.test> | Offsite plan    | 2026-03-12T09:00:00Z | The walrus offsite is in May.    |
      | INBOX    | Grace <grace@example.test> | Team lunch      | 2026-03-13T12:00:00Z | The otter lunch is on Friday.    |
      | Archive  | Dave <dave@example.test>   | Old contract    | 2026-02-02T09:00:00Z | The narwhal contract is signed.  |
      | Projects | Erin <erin@example.test>   | Roadmap draft   | 2026-03-05T09:00:00Z | The flamingo roadmap is drafted. |
      | INBOX    | Frank <frank@example.test> | Last year plans | 2025-06-15T09:00:00Z | The heron plan of last year.     |
    And the default scope holds the mail of the account "work" with the rules:
      | rule    | dimension | value      |
      | include | folder    | INBOX      |
      | include | folder    | Archive    |
      | include | since     | 2026-01-01 |

  Scenario: a mail moved to a folder no source keeps is forgotten at the next pass
    Given the indexer indexed the mail
    And the mail "Budget review" was moved from the INBOX of "work" to its folder "Trash"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Offsite plan |
      | Old contract |
      | Team lunch   |
    And a knowledge search for "pelican" no longer finds the mail "Budget review"
    And the last pass embedded no mail

  Scenario: a mail deleted in the client (moved to the Trash) is forgotten at the next pass
    Given the IMAP server of "work" marks its folder "Trash" as its Trash mailbox
    And the user changes the rules of the mail of "work" in the default scope to:
      | rule    | dimension | value      |
      | include | since     | 2026-01-01 |
    And the indexer indexed the mail
    And the mail "Budget review" was moved from the INBOX of "work" to its folder "Trash"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Offsite plan  |
      | Old contract  |
      | Roadmap draft |
      | Team lunch    |
    And a knowledge search for "pelican" no longer finds the mail "Budget review"
    And the last pass embedded no mail

  Scenario: a mail moved between kept folders is found once, under its new reference
    Given the indexer indexed the mail
    And the mail "Budget review" was moved from the INBOX of "work" to its folder "Archive"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Offsite plan  |
      | Old contract  |
      | Team lunch    |
    And a knowledge search for "pelican" finds the mail "Budget review" under a single reference
    And the last pass embedded only the mails:
      | Budget review |

  Scenario: a UIDVALIDITY change of a folder re-indexes that folder, no stale reference left
    Given the indexer indexed the mail
    And the server of "work" re-created its INBOX, renewing the UIDVALIDITY of its mail
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Offsite plan  |
      | Old contract  |
      | Team lunch    |
    And a knowledge search for "pelican" finds the mail "Budget review" under a single reference
    And a knowledge search for "walrus" finds the mail "Offsite plan" under a single reference
    And the last pass embedded only the mails:
      | Budget review |
      | Offsite plan  |
      | Team lunch    |

  Scenario: narrower rules forget the mail they leave out, the mail still kept is not embedded again
    Given the indexer indexed the mail
    And the user changes the rules of the mail of "work" in the default scope to:
      | rule    | dimension | value         |
      | include | folder    | INBOX         |
      | include | folder    | Archive       |
      | include | since     | 2026-03-11    |
      | exclude | sender    | @partner.test |
      | exclude | folder    | Archive       |
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Team lunch |
    And a knowledge search for "pelican" no longer finds the mail "Budget review"
    And a knowledge search for "walrus" no longer finds the mail "Offsite plan"
    And a knowledge search for "narwhal" no longer finds the mail "Old contract"
    And a knowledge search for "otter" finds the mail "Team lunch"
    And the last pass embedded no mail

  Scenario: wider rules embed the new matches only
    Given the indexer indexed the mail
    And the user changes the rules of the mail of "work" in the default scope to:
      | rule    | dimension | value      |
      | include | folder    | INBOX      |
      | include | folder    | Archive    |
      | include | folder    | Projects   |
      | include | since     | 2025-01-01 |
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review   |
      | Last year plans |
      | Offsite plan    |
      | Old contract    |
      | Roadmap draft   |
      | Team lunch      |
    And a knowledge search for "flamingo" finds the mail "Roadmap draft"
    And a knowledge search for "heron" finds the mail "Last year plans"
    And a knowledge search for "pelican" finds the mail "Budget review"
    And the last pass embedded only the mails:
      | Last year plans |
      | Roadmap draft   |

  Scenario: an account removed from the settings has its mail forgotten, a failing account keeps its mail
    Given the IMAP account "home" of "alice@home.test" holds the mails:
      | folder | from                  | subject      | date                 | body                          |
      | INBOX  | Mum <mum@family.test> | Sunday lunch | 2026-03-08T10:00:00Z | The hedgehog cake for Sunday. |
    And the IMAP account "club" of "alice@club.test" holds the mails:
      | folder | from                       | subject      | date                 | body                      |
      | INBOX  | Coach <coach@club.example> | Match report | 2026-03-09T18:00:00Z | The penguin match is won. |
    And the default scope also holds the mail of the accounts "home" and "club"
    And the indexer indexed the mail
    And the account "home" was removed from the settings
    And the server of "club" now refuses its login
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Match report  |
      | Offsite plan  |
      | Old contract  |
      | Team lunch    |
    And a knowledge search for "hedgehog" no longer finds the mail "Sunday lunch"
    And a knowledge search for "penguin" finds the mail "Match report"
    And the last pass embedded no mail
    And the pass ended idle, with the failures:
      | kind  | account | code              |
      | email | club    | email.auth_failed |

  Scenario: a source removed from a scope forgets only the mail no other scope keeps
    Given the scope "Projects" holds the mail of the account "work" with the rules:
      | rule    | dimension | value      |
      | include | folder    | INBOX      |
      | include | folder    | Projects   |
      | include | since     | 2026-01-01 |
    And the indexer indexed the mail
    And the user removes the mail of the account "work" from the scope "Projects"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Offsite plan  |
      | Old contract  |
      | Team lunch    |
    And a knowledge search for "pelican" finds the mail "Budget review"
    And the last pass embedded no mail
