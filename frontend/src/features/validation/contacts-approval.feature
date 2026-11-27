# language: en
@E28-5
Feature: Approving a contact change
  Adding or changing a contact asks first. The dialog says in one plain
  sentence what the change does and in which contacts account, names the
  contact as Kleia read it before asking, and lists the fields it sets. An
  update warns that a list given replaces the whole list, and that a
  contact changed in the meantime is not overwritten.

  Scenario: changing a contact names it, its account and its fields
    Given a pending "contacts.update" of the contact "Ana Lima" in "work", setting "jobTitle, emails"
    Then the dialog is titled "Change a contact"
    And the contact change reads "This changes the contact “Ana Lima” of “work”."
    And the contact change lists the fields "Job title, Emails"
    And the contact change says "Each list given (emails, phones, addresses, websites) replaces the contact’s whole list."
    And the contact change also says "If the contact changes before you approve, it is not overwritten."
    And the approve button reads "Approve and change"

  Scenario: adding a contact names the account it goes to
    Given a pending "contacts.create" of the contact "Léa Roy" in "home", setting "displayName, phones"
    Then the dialog is titled "Add a contact"
    And the contact change reads "This adds “Léa Roy” to the contacts of “home”."
    And the contact change lists the fields "Name, Phones"
    And the approve button reads "Approve and add"

  Scenario: the contact change is translated
    Given a pending "contacts.update" of the contact "Ana Lima" in "work", setting "jobTitle, emails", shown in "fr"
    Then the dialog is titled "Modifier un contact"
    And the contact change reads "Ceci modifie le contact « Ana Lima » de « work »."
    And the contact change lists the fields "Fonction, E-mails"
