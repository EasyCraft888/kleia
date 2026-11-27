# language: en
@E28-2
Feature: Turning on the contacts of a connected Gmail or Outlook account
  The contacts of a connected Gmail or Outlook account are an account of
  the contacts module of their own (ADR 0081), off by default. Turning
  them on in Settings › Contacts signs in once more, in the system
  browser, asking the contacts scopes only, with the email address as the
  login hint: the contacts get a refresh token of their own, in the
  system keychain, never in config.yaml. The email account and its token
  are never written: contacts refused, or turned off, leave the mail as it
  was.

  Google and Microsoft are faked on loopback, their authorization servers,
  the People API and Microsoft Graph, and so is the system browser: it
  follows the consent page back to Kleia, as after the user's click.
  Nothing reaches the network.

  Background:
    Given Google and Microsoft, faked on loopback, know the Google account "alice@gmail.test" and the Microsoft account "alice@contoso.test"
    And the email settings hold the connected Gmail account "perso" of "alice@gmail.test"
    And the email settings hold the connected Outlook account "work" of "alice@contoso.test" on the app "outlook-app-1" of the tenant "contoso.test"

  Scenario: the contacts of a connected account are off by default
    When the user opens Settings › Contacts
    Then Settings › Contacts lists the contacts:
      | account | address            | kind      | on  |
      | perso   | alice@gmail.test   | google    | off |
      | work    | alice@contoso.test | microsoft | off |
    And the configuration file holds no contacts account

  Scenario: turning the contacts on for a connected Gmail account asks once, for the contacts only, and leaves the mail account unchanged
    When the user turns on, in Settings › Contacts, the contacts of "perso"
    Then the contacts of "perso" are on in Settings › Contacts
    And the browser was opened once, on Google's consent page for Kleia's client, asking only "contacts" and "userinfo.email" for the login hint "alice@gmail.test"
    And the configuration file holds the contacts account "perso" of kind "google" for "alice@gmail.test", and no secret
    And the system keychain holds the contacts' own refresh token for "alice@gmail.test" under "module/contacts/accounts/perso/refreshtoken"
    And the email account "perso" and its refresh token are as they were before

  Scenario: turning the contacts on for a connected Outlook account signs the user's own app in with the contacts scopes only
    When the user turns on, in Settings › Contacts, the contacts of "work"
    Then the contacts of "work" are on in Settings › Contacts
    And the browser was opened once, on Microsoft's consent page of the tenant "contoso.test" for the app "outlook-app-1", asking only "offline_access", "User.Read" and "Contacts.ReadWrite" for the login hint "alice@contoso.test"
    And the configuration file holds the contacts account "work" of kind "microsoft" for "alice@contoso.test" on the app "outlook-app-1" of the tenant "contoso.test", and no secret
    And the system keychain holds the contacts' own refresh token for "alice@contoso.test" under "module/contacts/accounts/work/refreshtoken"
    And the email account "work" and its refresh token are as they were before

  Scenario Outline: a contacts sign-in that does not give the contacts is refused with its own code, writes nothing, and leaves the mail
    Given <in the browser>
    When the user turns on, in Settings › Contacts, the contacts of "<account>"
    Then turning the contacts on is refused with the code "<code>" naming the account "<account>"
    And the contacts of "<account>" are off in Settings › Contacts
    And the configuration file and the system keychain hold nothing of the contacts
    And the email account "<account>" and its refresh token are as they were before

    Examples:
      | account | in the browser                                         | code                      |
      | perso   | the user signs in to Google as "carol@gmail.test"      | contacts.account_mismatch |
      | work    | the user signs in to Microsoft as "carol@contoso.test" | contacts.account_mismatch |
      | perso   | the user unticks the contacts in Google's consent page | contacts.scope_missing    |
      | work    | the Outlook app was not given the Contacts permission  | contacts.scope_missing    |
      | perso   | the user refuses the access in the consent page        | contacts.sign_in_denied   |

  Scenario: turning the contacts off deletes the contacts account and its token, and leaves the mail
    Given the user turned on, in Settings › Contacts, the contacts of "perso"
    When the user turns off, in Settings › Contacts, the contacts of "perso"
    Then the contacts of "perso" are off in Settings › Contacts
    And the configuration file and the system keychain hold nothing of the contacts
    And the email account "perso" and its refresh token are as they were before

  Scenario: contacts left for another address under the same id are shown mismatched, and turning them on signs the new address in
    Given the user turned on, in Settings › Contacts, the contacts of "perso"
    And the email settings hold the connected Gmail account "perso" of "bob@gmail.test"
    And the user signs in to Google as "bob@gmail.test"
    When the user opens Settings › Contacts
    Then the contacts of "perso" are off in Settings › Contacts with the code "contacts.account_mismatch"
    When the user turns on, in Settings › Contacts, the contacts of "perso"
    Then the contacts of "perso" are on in Settings › Contacts
    And the configuration file holds the contacts account "perso" of kind "google" for "bob@gmail.test", and no secret

  Scenario: a contacts account of another source holding the id is refused before any sign-in
    Given the configuration file holds a contacts account "perso" of kind "microsoft"
    When the user turns on, in Settings › Contacts, the contacts of "perso"
    Then turning the contacts on is refused with the code "contacts.account_id_taken" naming the account "perso"
    And the browser was never opened

  Scenario Outline: contacts turned on are read with their own token, never the mail's
    Given the user turned on, in Settings › Contacts, the contacts of "<account>"
    And the <provider> contacts of "<address>" hold "Hélène Dupré" and "Bob Martin"
    When Kleia lists the contacts of "<account>" matching "helene"
    Then the contacts listed are "Hélène Dupré"
    And the <provider> contacts API was only called with access tokens of the contacts' own refresh token

    Examples:
      | account | address            | provider  |
      | perso   | alice@gmail.test   | Google    |
      | work    | alice@contoso.test | Microsoft |
