# language: en
@E28-3
Feature: The contacts of an app installed on the computer
  On a Mac, Kleia reads the contacts of the Contacts app; on Windows, those
  of an account of classic Outlook (ADR 0081 § Installed apps). It reaches
  the app through its automation interface only, with closed scripts
  embedded in Kleia (ADR 0029). The kind of an app is offered only where
  the app is installed, found without asking it anything: only the user's
  "Connect" makes the system ask whether Kleia may control it. A refused
  permission, the app gone, and the account removed from the app each
  have their own code. Both kinds are read-only.

  The apps are faked behind the automation bridge: no app runs, no Apple
  event is sent, nothing reaches the network.

  Scenario: a refused permission is reported as contacts.automation_denied
    Given Contacts is installed on this Mac with the groups:
      | id         | name   |
      | G1:ABGroup | Family |
    And macOS refuses Kleia the control of Contacts
    When the user connects, in the contacts settings, the Contacts account "mac"
    Then connecting the contacts app is refused with the code "contacts.automation_denied" naming the account "mac"

  Scenario: a permission taken back later is reported as contacts.automation_denied on the next read
    Given Contacts is installed on this Mac with the groups:
      | id         | name   |
      | G1:ABGroup | Family |
    And the user connected and saved the Contacts contacts account "mac"
    And macOS refuses Kleia the control of Contacts
    When Kleia lists the contacts of the app account "mac"
    Then the contacts app call is refused with the code "contacts.automation_denied" naming the account "mac"

  Scenario: a refusal in classic Outlook's programmatic-access warning is reported as contacts.automation_denied
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the contact folders:
      | id  | name    |
      | F01 | Clients |
    And the user denies Kleia the contacts in Outlook's programmatic-access warning
    When the user connects, in the contacts settings, the classic Outlook account "work"
    Then connecting the contacts app is refused with the code "contacts.automation_denied" naming the account "work"

  Scenario: Contacts is offered without being asked, and connecting asks it for its groups only
    Given Contacts is installed on this Mac with the groups:
      | id         | name   |
      | G1:ABGroup | Family |
    Then the settings offer the contacts kind "apple_contacts", but not "outlook_classic"
    And the contacts app was asked nothing
    When the user connects, in the contacts settings, the Contacts account "mac"
    Then the contacts connection offers the app accounts "Contacts"
    And the contacts app was asked for its groups only

  Scenario: connecting classic Outlook offers its accounts that have an address
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the contact folders:
      | id  | name    |
      | F01 | Clients |
    And classic Outlook also holds a contacts account without an address
    Then the settings offer the contacts kind "outlook_classic", but not "apple_contacts"
    When the user connects, in the contacts settings, the classic Outlook account "work"
    Then the contacts connection offers the app accounts "alice@corp.test"

  Scenario: an app that is not installed is not offered, and its account is contacts.app_unavailable
    Given Contacts is not installed on this Mac
    And the user saved the Contacts account "mac"
    Then the settings offer neither the contacts kind "apple_contacts" nor "outlook_classic"
    When Kleia lists the contacts of the app account "mac"
    Then the contacts app call is refused with the code "contacts.app_unavailable" naming the account "mac"
    And the contacts app was asked nothing

  Scenario: the contacts of Contacts are read with their fields and their groups
    Given Contacts is installed on this Mac with the groups:
      | id         | name   |
      | G1:ABGroup | Family |
      | G2:ABGroup | Work   |
    And the user connected and saved the Contacts contacts account "mac"
    And the app holds the contact "Léa Martin" of "Acme", email "lea@acme.test" (work), phone "+33 6 12 34 56 78" (iPhone), born "1990-05-17", in the groups "G1:ABGroup, G2:ABGroup"
    And the app holds the contact "Bob Durand" of "", email "bob@home.test" (_$!<Home>!$_), phone "01 23 45 67 89" (_$!<Home>!$_), born "--12-24", in the groups "G2:ABGroup"
    When Kleia lists the contacts of the app account "mac"
    Then the app account lists the contacts, in order:
      | name       | organization | emails             | phones                    | birthday   | groups                |
      | Bob Durand |              | bob@home.test home | 01 23 45 67 89 home       | --12-24    | G2:ABGroup            |
      | Léa Martin | Acme         | lea@acme.test work | +33 6 12 34 56 78 mobile  | 1990-05-17 | G1:ABGroup G2:ABGroup |
    And the app account "mac" has the groups "Family, Work"
    And reading "Léa Martin" of the app account "mac" by its reference gives the same contact

  Scenario: the contacts of an app account are listed by group and by text
    Given Contacts is installed on this Mac with the groups:
      | id         | name   |
      | G1:ABGroup | Family |
    And the user connected and saved the Contacts contacts account "mac"
    And the app holds the contact "Léa Martin" of "Acme", email "lea@acme.test" (work), phone "+33 6 12 34 56 78" (iPhone), born "", in the groups "G1:ABGroup"
    And the app holds the contact "Bob Durand" of "", email "bob@home.test" (home), phone "04 72 00 11 22" (home), born "", in the groups ""
    When Kleia lists the contacts of the group "G1:ABGroup" of the app account "mac"
    Then the app account lists the names "Léa Martin"
    When Kleia searches the contacts of the app account "mac" for "lea"
    Then the app account lists the names "Léa Martin"
    When Kleia searches the contacts of the app account "mac" for "0472"
    Then the app account lists the names "Bob Durand"

  Scenario: the contacts of classic Outlook are read, its contact folders as groups
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the contact folders:
      | id  | name    |
      | F01 | Clients |
    And the user connected and saved the classic Outlook contacts account "work"
    And the app holds the contact "Zoé Morel" of "Globex", email "zoe@globex.test" (other), phone "+44 20 7946 0000" (work), born "1985-03-02", in the groups "F01"
    And the app holds the contact "Yann Petit" of "", email "yann@home.test" (other), phone "06 00 00 00 00" (mobile), born "", in the groups ""
    When Kleia lists the contacts of the app account "work"
    Then the app account lists the contacts, in order:
      | name       | organization | emails                | phones                | birthday   | groups |
      | Yann Petit |              | yann@home.test other  | 06 00 00 00 00 mobile |            |        |
      | Zoé Morel  | Globex       | zoe@globex.test other | +44 20 7946 0000 work | 1985-03-02 | F01    |
    And the app account "work" has the groups "Clients"
    And reading "Zoé Morel" of the app account "work" by its reference gives the same contact

  Scenario Outline: the contacts of an app cannot be changed
    Given <the app is installed> with the account "alice@corp.test" and the groups:
      | id   | name    |
      | <id> | Clients |
    And the user connected and saved the <app> contacts account "<account>"
    When Kleia changes a contact of the app account "<account>"
    Then the contacts app call is refused with the code "contacts.read_only" naming the account "<account>"
    And the contacts app was asked for nothing more than connecting

    Examples:
      | the app is installed                                  | app             | account | id         |
      | Contacts is installed on this Mac                     | Contacts        | mac     | G1:ABGroup |
      | classic Outlook is installed on this Windows computer | classic Outlook | work    | F01        |

  Scenario: an account removed from classic Outlook is contacts.app_account_missing
    Given classic Outlook is installed on this Windows computer with the account "alice@corp.test" and the contact folders:
      | id  | name    |
      | F01 | Clients |
    And the user connected and saved the classic Outlook contacts account "work"
    And the account "alice@corp.test" was removed from classic Outlook's contacts
    When Kleia lists the contacts of the app account "work"
    Then the contacts app call is refused with the code "contacts.app_account_missing" naming the account "work"
