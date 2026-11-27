# language: en
@E28-6
Feature: Contacts in the search scopes of the settings
  A scope of Settings › Semantic search offers "Add contacts": the user
  picks a contacts account and, optionally, groups to include and groups to
  leave out (ADR 0081). Each contact source shows what it keeps and the
  progress of its account. The "Add emails" dialog lets the user name
  contacts or groups whose addresses are included or excluded: they are
  found by their name, and saved as rules on their references. A rule of a
  source whose contact or group no longer resolves is reported under it.

  Background:
    Given the contacts account "people" with the groups "Family" and "Clients"
    And the contacts:
      | name       | addresses     |
      | Ana Lima   | ana@acme.test |
      | Bruno Diaz |               |
    And the email account "work"
    And the embedder is local and the index is on this computer

  Scenario: a contact source is saved with the groups chosen
    When I add to the scope "Default" the contacts of "people", leaving out the group "Clients"
    Then the scope "Default" gets the contact source of "people" with exactly the rules:
      | rule    | dimension | value               |
      | exclude | group     | people.s:grp-Clients |

  Scenario: a contact source shows what it keeps and its progress, and can be removed
    Given the scope "Default" holds the contacts of "people", only the group "Family"
    And the indexer has indexed 2 of the 3 contacts of "people"
    When I open the section "Semantic search"
    Then the contact source of "people" keeps "Family"
    And it shows "2 / 3 contacts"
    When I remove the contacts of "people"
    Then the contact source of "people" is removed from the scope "Default"

  Scenario: an email source includes a contact and excludes a group, picked by their names
    When I open "Add emails" in the scope "Default" and pick the account "work"
    And I include the contact found by "ana"
    And I exclude the group found by "fam"
    And I save the emails, keeping all the mail
    Then the scope "Default" gets the email source of "work" with exactly the rules:
      | rule    | dimension     | value               |
      | include | contact       | people.s:ana        |
      | exclude | contact_group | people.s:grp-Family |

  Scenario: an email source shows the names of its contacts, and a rule that no longer resolves
    Given the scope "Default" holds the emails of "work" including the contacts "people.s:ana" and "people.s:gone"
    And the last pass could not resolve a contact rule of "work"
    When I open the section "Semantic search"
    Then it says "A contact or a group named by a rule of “work” no longer exists, or its contacts are off: that rule keeps no email."
    When I edit the emails of "work"
    Then the included contacts are "Ana Lima" and "Contact or group not found"
