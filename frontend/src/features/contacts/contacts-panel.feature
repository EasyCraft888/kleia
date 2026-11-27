# language: en
@E28-7
Feature: The contacts panel
  The "Contacts" panel lists the contacts of every enabled contacts source,
  sorted by name: each shows its name, its organization, its first email
  address and its account. A search box, an account filter and a group
  filter narrow the list, read again by Kleia. A contact opens on its card:
  its emails and phones as links the system opens, its addresses, its
  organization and title, its birthday, its groups and its source, never
  its notes. The panel is read-only. A source that fails shows its own
  message; the others still show.

  Scenario: the contacts of two sources are listed by name
    Given the contacts sources hold:
      | account | name            | organization | email                | group  |
      | home    | Charles Babbage |              | charles@example.test | Family |
      | work    | Ada Lovelace    | Engines Ltd  | ada@example.test     | Team   |
    When the user opens the contacts panel in "en"
    Then the panel lists, in order:
      | name            | organization | email                | account |
      | Ada Lovelace    | Engines Ltd  | ada@example.test     | work    |
      | Charles Babbage |              | charles@example.test | home    |

  Scenario: the search narrows the list, read again by Kleia
    Given the contacts sources hold:
      | account | name            | organization | email                | group  |
      | home    | Charles Babbage |              | charles@example.test | Family |
      | work    | Ada Lovelace    | Engines Ltd  | ada@example.test     | Team   |
    And the user opened the contacts panel in "en"
    When the user searches "lovelace"
    Then the panel lists, in order:
      | name         | organization | email            | account |
      | Ada Lovelace | Engines Ltd  | ada@example.test | work    |
    And Kleia was last asked for the account "", the group "" and the text "lovelace"

  Scenario: the account and the group filters narrow the list
    Given the contacts sources hold:
      | account | name            | organization | email                | group  |
      | home    | Charles Babbage |              | charles@example.test | Family |
      | home    | Mary Somerville |              | mary@example.test    |        |
      | work    | Ada Lovelace    | Engines Ltd  | ada@example.test     | Team   |
    And the user opened the contacts panel in "en"
    When the user picks the account "home (home@example.test)"
    Then the panel lists, in order:
      | name            | organization | email                | account |
      | Charles Babbage |              | charles@example.test | home    |
      | Mary Somerville |              | mary@example.test    | home    |
    When the user picks the group "Family"
    Then the list holds only "Charles Babbage"

  Scenario: a contact's card shows its details, its phones and emails as links
    Given the contacts sources hold:
      | account | name         | organization | email            | group |
      | work    | Ada Lovelace | Engines Ltd  | ada@example.test | Team  |
    And the contact "Ada Lovelace" has the job title "Countess", the phone "+44 20 7946 0000", the address "12 St James's Square, London" and the birthday "1815-12-10"
    And the user opened the contacts panel in "en"
    When the user opens the contact "Ada Lovelace"
    Then the keyboard focus is on the heading "Ada Lovelace"
    And the card shows:
      | text                                     |
      | Countess · Engines Ltd                   |
      | December 10, 1815                        |
      | 12 St James's Square                     |
      | London                                   |
      | Team                                     |
      | work · Google Contacts · work@example.test |
    And the card links:
      | link             | to                      |
      | ada@example.test | mailto:ada@example.test |
      | +44 20 7946 0000 | tel:+442079460000       |
    And the card does not show the notes
    When the user clicks the link "+44 20 7946 0000"
    Then the system was asked to open "tel:+442079460000"
    When the user goes back to the contacts
    Then the list holds only "Ada Lovelace"
    And the keyboard focus is on the row of "Ada Lovelace"

  Scenario: the card is in the user's language
    Given the contacts sources hold:
      | account | name         | organization | email            | group |
      | work    | Ada Lovelace | Engines Ltd  | ada@example.test | Team  |
    And the contact "Ada Lovelace" has the job title "Countess", the phone "+44 20 7946 0000", the address "12 St James's Square, London" and the birthday "1815-12-10"
    And the user opened the contacts panel in "fr"
    When the user opens the contact "Ada Lovelace"
    Then the card shows:
      | text             |
      | Anniversaire     |
      | 10 décembre 1815 |
      | domicile         |

  Scenario: a failing source shows its own message while the others still show
    Given the contacts sources hold:
      | account | name         | organization | email            | group |
      | work    | Ada Lovelace | Engines Ltd  | ada@example.test |       |
    And the source "nas" fails with the code "contacts.unreachable"
    When the user opens the contacts panel in "en"
    Then the alert says "Some contacts could not be read; the others are shown."
    And the alert also says "The contacts of “nas” do not answer."
    And the list holds only "Ada Lovelace"

  Scenario: a search matching none of the contacts read says so beside a failing source
    Given the contacts sources hold:
      | account | name         | organization | email            | group |
      | work    | Ada Lovelace | Engines Ltd  | ada@example.test |       |
    And the source "nas" fails with the code "contacts.unreachable"
    And the user opened the contacts panel in "en"
    When the user searches "babbage"
    Then the alert says "Some contacts could not be read; the others are shown."
    And the panel says "No contact matches."

  Scenario: a contact gone since the listing says so on its card
    Given the contacts sources hold:
      | account | name         | organization | email            | group |
      | work    | Ada Lovelace | Engines Ltd  | ada@example.test |       |
    And the contact "Ada Lovelace" was deleted since
    And the user opened the contacts panel in "en"
    When the user opens the contact "Ada Lovelace"
    Then the alert says "This contact no longer exists."

  Scenario: without a contacts source, the panel points to Settings › Contacts
    Given no contacts source is turned on
    When the user opens the contacts panel in "en"
    Then the panel says "No contacts are turned on."
    When the user clicks "Open Settings › Contacts"
    Then Settings › Contacts is opened

  Scenario: sources without contacts say so
    Given the contacts sources hold no contact
    When the user opens the contacts panel in "en"
    Then the panel says "No contacts yet."
