# language: en
@E10-7
Feature: Signing a Gmail account in from the settings
  A Gmail account is added from the settings, beside the other accounts
  (ADR 0028). The user types nothing but the account's name and signs in
  with Google in the system browser: OAuth 2.0 with a loopback redirect and
  PKCE (ADR 0027), always with Kleia's own client, linked in at build time
  (ADR 0041, ADR 0042). A build without it does not offer Gmail. The
  account's address is the one Google reports, never typed.

  Nothing is written before Save. Save writes the refresh token to the
  system keychain, never to config.yaml. A sign-in belongs to the form it
  was made from: closed, it no longer lets the account be saved. Removing
  the account deletes its tokens.

  Kleia renews the access token by itself, with the refresh token in the
  keychain, and keeps a refresh token Google replaces. When Google refuses
  the refresh token, the account fails with "email.auth_failed" until the
  user signs in again; when Google cannot be reached, it fails with
  "email.unreachable". Its tokens are kept either way.

  Google is faked on loopback, and so is the system browser: it follows
  Google's redirection back to Kleia, as after the user's click. Nothing
  reaches the network.

  Background:
    Given the email module is switched on in the settings
    And Google's sign-in, faked on loopback, knows Kleia's client "kleia-desktop" with the secret "client-secret-1" and the Google account "alice@gmail.test"
    And the Gmail mailbox of "alice@gmail.test" holds the message "Welcome to Gmail"

  Scenario: a Gmail account signs in and its address comes from Google
    When the user signs in, from the settings, the Gmail account "perso"
    Then the sign-in offers the address "alice@gmail.test", and no token reaches the interface
    And the browser was opened once, on Google's consent page for the client "kleia-desktop", asking with a PKCE challenge for offline access to "gmail.readonly" and "gmail.send"
    And Google gave its code once, to Kleia's loopback address, against the verifier of that challenge
    And Kleia's sign-in address no longer answers
    And the configuration file and the system keychain are as they were before

  Scenario: a build without Kleia's Google client does not offer Gmail for a new account
    Given Kleia is built without a Google client of its own
    When the user opens the settings of the email module
    Then the settings offer the kind "imap_smtp" for a new account, but not the kind "gmail"

  Scenario: a signed-in Gmail account passes the connection test, before and after Save
    Given the user signed in, from the settings, the Gmail account "perso"
    When the user tests the Gmail account "perso" with the address "alice@gmail.test"
    Then the test reports the side "read" as succeeded
    And the test reports the side "send" as succeeded
    When the user saves the Gmail account "perso" with the address "alice@gmail.test"
    And the user tests the Gmail account "perso" with the address "alice@gmail.test"
    Then the test reports the side "read" as succeeded
    And the test reports the side "send" as succeeded

  Scenario: a signed-in Gmail account is saved beside an IMAP one, its token in the keychain only
    Given a mail server on loopback TLS, for IMAP and SMTP, with the users:
      | username        | password    |
      | alice@work.test | work-pass-2 |
    And the inbox of "alice@work.test" holds the message "Budget 2027"
    And the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the user signed in, from the settings, the Gmail account "perso"
    When the user saves the Gmail account "perso" with the address "alice@gmail.test"
    Then the configuration file gives the Gmail account "perso" only the address "alice@gmail.test", and no secret
    And the system keychain holds Google's refresh token for "alice@gmail.test" under "module/email/accounts/perso/refreshtoken"
    And the system keychain holds nothing under "module/email/accounts/perso/clientsecret"
    And the inbox, opened without a restart, lists "Welcome to Gmail" from the account "perso"
    And the inbox, opened again, lists "Budget 2027" from the account "work"

  Scenario Outline: a Gmail account is not saved without a sign-in of its own, and nothing is written
    Given <before>
    When the user saves the Gmail account "perso" with the address "alice@gmail.test"
    Then the settings refuse the account with the code "settings.sign_in_required" naming the id "perso"
    And the configuration file and the system keychain are as they were before

    Examples:
      | before                                                                                 |
      | no sign-in was made from the settings                                                  |
      | the user signed in, from the settings, the Gmail account "perso", then closed the form |
      | the user signed in, from the settings, the Gmail account "home"                        |

  Scenario Outline: a sign-in that does not complete stores nothing and closes Kleia's sign-in address
    Given <in the browser>
    When the user signs in, from the settings, the Gmail account "perso"
    Then the sign-in is refused with the code "<code>"
    And Kleia's sign-in address no longer answers
    And the configuration file and the system keychain are as they were before

    Examples:
      | in the browser                                              | code                 |
      | the user refuses the access in Google's page                | email.sign_in_denied |
      | the user allows only "gmail.send" in Google's page          | email.sign_in_denied |
      | the user closes the account form while Google's page is open | cancelled            |

  Scenario: a call to Kleia's sign-in address with another state is turned away, and the sign-in still completes
    Given before the user allows the access, another page calls Kleia's sign-in address with another state
    When the user signs in, from the settings, the Gmail account "perso"
    Then that call was turned away with the status 400
    And the sign-in offers the address "alice@gmail.test", and no token reaches the interface

  Scenario: removing a Gmail account deletes its tokens
    Given the user signed in and saved, from the settings, the Gmail account "perso"
    When the user removes the account "perso" from the settings
    Then the system keychain holds nothing under "module/email/accounts/perso/"
    And the configuration file has no email account "perso"

  Scenario: expired access tokens are renewed without signing in again, and a replaced refresh token is kept
    Given Google's access tokens expire as soon as they are issued, and each renewal hands out a new refresh token
    And the user signed in and saved, from the settings, the Gmail account "perso"
    And the user opened the inbox
    When the user opens the inbox again
    Then the inbox lists "Welcome to Gmail" from the account "perso", with no account error
    And Google renewed the access token at least 2 times, and the browser was opened only for the sign-in
    And the system keychain holds Google's refresh token for "alice@gmail.test" under "module/email/accounts/perso/refreshtoken"

  Scenario Outline: when Google refuses or cannot renew the access, the account fails with its code and keeps its tokens
    Given Google's access tokens expire as soon as they are issued
    And the user signed in and saved, from the settings, the Gmail account "perso"
    And <google>
    When the user opens the inbox
    Then the inbox reports the account "perso" failing with the code "<code>"
    And the system keychain still holds Google's refresh token for "alice@gmail.test" under "module/email/accounts/perso/refreshtoken"
    And the browser was opened only for the sign-in

    Examples:
      | google                                         | code              |
      | Google no longer accepts the refresh token     | email.auth_failed |
      | Google's token endpoint does not answer        | email.unreachable |
      | Google's token endpoint answers with a server error | email.unreachable |
