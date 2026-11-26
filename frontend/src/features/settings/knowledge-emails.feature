# language: en
@E24-7
Feature: Email sources in the semantic search settings
  A scope of Settings › Semantic search offers "Add emails": the user picks
  an email account, folders of that account, senders or domains to include
  or exclude, and a since date. The presets "last 3 / 6 / 12 months" write a
  fixed date, computed from today; the field starts at 12 months ago.
  IMAP, Gmail and Outlook accounts can be picked; the accounts that cannot
  be indexed yet (the mail apps) are shown greyed with the reason. When the embedder or the
  index store sends content off the computer, saving the source asks a
  confirmation that names where the emails go (ADR 0068); nothing is saved
  until it is confirmed. Each email source shows the progress of its
  account in the indexing pass, or the account's error with "Reconnect",
  which opens the account in Settings › Emails.

  Background:
    Given today is 2026-11-26
    And the email accounts:
      | account     | kind            | indexable | reason                     |
      | work        | imap_smtp       | yes       |                            |
      | perso_gmail | gmail           | yes       |                            |
      | desk        | outlook_classic | no        | email.indexing_unsupported |
      | mac_mail    | apple_mail      | no        | email.indexing_unsupported |
    And the account "work" has the folders "INBOX", "Archive" and "Newsletters"
    And the configured providers "openai" (remote) and "lmstudio" (local)
    And the embedder is "lmstudio" and the index is on this computer

  Scenario: an IMAP source is saved with exactly the rules chosen
    When I add to the scope "Default" the emails of "work" in the folders "INBOX" and "Archive", excluding the sender "@newsletter.example.com", with the preset "Last 6 months"
    Then the scope "Default" gets the email source of "work" with exactly the rules:
      | rule    | dimension | value                   |
      | include | folder    | INBOX                   |
      | include | folder    | Archive                 |
      | include | since     | 2026-05-26              |
      | exclude | sender    | @newsletter.example.com |

  Scenario: accounts that cannot be indexed yet are greyed with their reason
    When I open "Add emails" in the scope "Default"
    Then the account "work" can be picked
    And the account "perso_gmail" can be picked
    And the accounts are greyed with their reason:
      | account  | reason                                                                                                   |
      | desk     | The mail of “desk” cannot be searched yet: only IMAP, Gmail and Outlook accounts are indexed for now.     |
      | mac_mail | The mail of “mac_mail” cannot be searched yet: only IMAP, Gmail and Outlook accounts are indexed for now. |
    And the since date is "2025-11-26"

  Scenario: with a remote embedder, saving warns where the emails go, and Cancel saves nothing
    Given the embedder is "openai"
    When I add to the scope "Default" the emails of "work" in the folder "INBOX"
    Then a confirmation says "The content of your indexed emails is sent to openai."
    And no email source is saved yet
    When I click "Cancel" in the confirmation
    Then no email source is saved

  Scenario: a trusted store and a local embedder save without a warning
    Given the index is on the Qdrant server "https://qdrant.example.com:6333", marked trusted
    When I add to the scope "Default" the emails of "work" in the folder "INBOX"
    Then no confirmation says that the emails leave the computer
    And the scope "Default" gets the email source of "work" with exactly the rules:
      | rule    | dimension | value      |
      | include | folder    | INBOX      |
      | include | since     | 2025-11-26 |

  Scenario: a malformed sender shows its message and blocks the save
    When I add to the scope "Default" the emails of "work" in the folder "INBOX", excluding the sender "ana@"
    Then the dialog "Add emails" shows "“ana@” is not a valid value for a rule on “sender”."
    And no email source is saved

  Scenario: an email source shows the progress of its account, then its failure with Reconnect
    Given the scope "Default" holds the emails of "work"
    When I open the section "Semantic search"
    And the indexer reports 12 of 40 emails done for "work"
    Then the email source "work" shows "12 / 40 emails"
    When the indexer reports that "work" failed with the code "email.auth_failed"
    Then the email source "work" shows "The mail server of “work” refused the credentials." with "Reconnect"
    When I click "Reconnect" on the email source "work"
    Then the page "Emails" is open on the account "work"
