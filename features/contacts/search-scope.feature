# language: en
@E28-6
Feature: Contacts in the search scope
  A scope may include the contacts of a contacts account (a "contact"
  source, ADR 0081), all of them or those of some groups, and leave some
  groups out. Each contact is one item of the index: its names,
  organization, job title, emails, phones, addresses and notes, with its
  account and every group it is in. Each pass lists the account's contacts
  and diffs them against the index, with no cursor: a new contact is
  embedded, a changed one embedded again, a missing one forgotten. A
  passage of a contact taints the conversation as the source "contacts",
  even when the user's settings ignore the "knowledge" source.

  An email source rule may name a contact or a group, to include or to
  exclude: it stands for every address of the contact, or of every contact
  of the group. The rule is resolved again at every pass and applied as
  sender rules, on the listing of the mail and at search time: a contact
  who gains an address widens the rule at the next pass. A reference that
  no longer resolves matches nothing: an include keeps no mail from it, an
  exclude excludes nothing, and the pass reports
  knowledge.contact_unresolved.

  The scenarios run the real indexer, the real SQLite index, the contacts
  module's feed over in-memory contacts behind the module's factories, the
  email module's feed over an in-memory IMAP server on loopback, and
  knowledge.search wrapped by the real security core, with the
  deterministic fake embedder: never the network.

  Background:
    Given the IMAP account "work" of "alice@work.test" holds the mails:
      | folder | from                           | subject         | date                 | body                              |
      | INBOX  | Ana <ana@acme.test>            | Budget review   | 2026-03-10T09:00:00Z | The pelican budget is approved.   |
      | INBOX  | Ana <ana.lima@home.test>       | Weekend plans   | 2026-03-11T09:00:00Z | The heron walk is on Sunday.      |
      | INBOX  | Bruno <bruno@example.test>     | Family dinner   | 2026-03-12T09:00:00Z | The walrus dinner is at eight.    |
      | INBOX  | Zoé <zoe@example.test>         | Holiday photos  | 2026-03-13T09:00:00Z | The narwhal photos are online.    |
      | INBOX  | Carol <carol@other.test>       | Supplier quote  | 2026-03-14T09:00:00Z | The flamingo quote is attached.   |
    And the contacts source "people" holds the contacts:
      | name       | organization | job title | emails             | phones         | groups  | notes                    |
      | Ana Lima   | Acme         | CFO       | ana@acme.test      | 06 12 34 56 78 | Clients |                          |
      | Bruno Diaz |              |           | bruno@example.test |                | Family  | Met at the heron reserve |
      | Zoé Martin |              |           | zoe@example.test   |                | Family  |                          |

  Scenario: a scope includes the contacts of a source, each found by its content, as contacts
    Given the default scope holds the contacts of "people"
    When the indexer indexes the contacts
    Then the index holds exactly the contacts:
      | Ana Lima   |
      | Bruno Diaz |
      | Zoé Martin |
    And a knowledge search for "Acme" finds the contact "Ana Lima"
    And a knowledge search for "reserve" finds the contact "Bruno Diaz"
    And the search result taints the conversation as "contacts"
    And the pass ended idle, with no failure

  Scenario: a contact passage taints the conversation even when the knowledge source is ignored
    Given the default scope holds the contacts of "people"
    And the user's contamination settings no longer count the source "knowledge"
    When the indexer indexes the contacts
    Then a knowledge search for "Acme" finds the contact "Ana Lima"
    And the search result taints the conversation as "contacts"

  Scenario: a group rule keeps the contacts of the group, and an excluded group is left out
    Given the default scope holds the contacts of "people" with the rules:
      | rule    | dimension | value   |
      | exclude | group     | Clients |
    When the indexer indexes the contacts
    Then the index holds exactly the contacts:
      | Bruno Diaz |
      | Zoé Martin |
    And the embedder never received any of the texts:
      | Acme |

  Scenario: an included group keeps only its contacts
    Given the default scope holds the contacts of "people" with the rules:
      | rule    | dimension | value  |
      | include | group     | Family |
    When the indexer indexes the contacts
    Then the index holds exactly the contacts:
      | Bruno Diaz |
      | Zoé Martin |

  Scenario: the contacts are kept in sync: changed embedded again, deleted forgotten, new embedded, the others not read again
    Given the default scope holds the contacts of "people"
    And the indexer indexed the contacts
    When the contact "Bruno Diaz" of "people" now has the notes "Plays the oboe"
    And the contact "Zoé Martin" was deleted from "people"
    And the contacts source "people" also holds the contact "Chloé Petit" of "chloe@example.test"
    And the indexer indexes the contacts
    Then the index holds exactly the contacts:
      | Ana Lima    |
      | Bruno Diaz  |
      | Chloé Petit |
    And a knowledge search for "oboe" finds the contact "Bruno Diaz"
    And a knowledge search for "reserve" finds no contact
    And the last pass embedded exactly the contacts:
      | Bruno Diaz  |
      | Chloé Petit |

  Scenario: an email rule including a contact keeps the mail of its addresses, widened when the contact gains one
    Given the default scope holds the mail of the account "work" with the contact rules:
      | rule    | dimension | value    |
      | include | contact   | Ana Lima |
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
    And the embedder never received any of the texts:
      | heron    |
      | walrus   |
      | narwhal  |
      | flamingo |
    When the contact "Ana Lima" of "people" gains the address "ana.lima@home.test"
    And the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review |
      | Weekend plans |
    And the pass ended idle, with no failure

  Scenario: an email rule excluding a group leaves out the mail of every contact of the group
    Given the default scope holds the mail of the account "work" with the contact rules:
      | rule    | dimension     | value  |
      | exclude | contact_group | Family |
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review  |
      | Supplier quote |
      | Weekend plans  |
    And the embedder never received any of the texts:
      | walrus  |
      | narwhal |

  Scenario: the search applies the contact rules of its scope, whatever another scope indexed
    Given the default scope holds the mail of the account "work" with the contact rules:
      | rule    | dimension | value    |
      | include | contact   | Ana Lima |
    And the scope "Everything" holds the mail of the account "work"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review  |
      | Family dinner  |
      | Holiday photos |
      | Supplier quote |
      | Weekend plans  |
    And a knowledge search for "pelican" finds the mail "Budget review"
    And a knowledge search for "walrus" finds no mail
    And a knowledge search for "flamingo" finds no mail

  Scenario: an included contact that no longer resolves keeps no mail from it, and the pass reports it
    Given the default scope holds the mail of the account "work" with the contact rules:
      | rule    | dimension | value            |
      | include | contact   | Zoé Martin       |
      | include | sender    | carol@other.test |
    And the contact "Zoé Martin" was deleted from "people"
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Supplier quote |
    And the pass ended idle, with the failures:
      | kind  | account | code                         |
      | email | work    | knowledge.contact_unresolved |

  Scenario: an excluded group whose account was turned off excludes nothing
    Given the default scope holds the mail of the account "work" with the contact rules:
      | rule    | dimension     | value   |
      | exclude | contact_group | Clients |
    And the contacts of "people" are turned off
    When the indexer indexes the mail
    Then the index holds exactly the mails:
      | Budget review  |
      | Family dinner  |
      | Holiday photos |
      | Supplier quote |
      | Weekend plans  |
    And the pass ended idle, with the failures:
      | kind  | account | code                         |
      | email | work    | knowledge.contact_unresolved |

  Scenario Outline: the settings refuse a malformed contact rule
    When a scope is saved with a <kind> source of "<account>" and the rule <rule> on "<dimension>" of "<value>"
    Then the scope is refused with the code "knowledge.invalid_rule_value"

    Examples:
      | kind    | account | rule    | dimension     | value                  |
      | email   | work    | include | contact       | not a reference        |
      | email   | work    | exclude | contact_group | people.aaaa:           |
      | contact | people  | include | group         | other.aaaa:grp-Family  |
      | contact | people  | exclude | group         | grp-Family             |
