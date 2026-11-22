# language: en
@E10-8
Feature: Signing an Outlook account in from the settings
  An Outlook or Microsoft 365 account is added from the settings, beside
  the other accounts (ADR 0028). The user types the client ID of the app
  they registered in their own Microsoft Entra admin center, and a tenant
  only if their organisation needs one: "common" otherwise, which takes any
  work, school or personal account. Then they sign in with Microsoft in the
  system browser: OAuth 2.0 with a loopback redirect to localhost and PKCE
  (ADR 0027). Kleia is a public client: there is no client secret, neither
  in the form nor sent to Microsoft. The account's address is the one
  Microsoft Graph reports, the mail address of the profile or else its user
  principal name, never typed.

  Nothing is written before Save. Save writes the refresh token to the
  system keychain, never to config.yaml. Microsoft hands out a new refresh
  token with every renewal: Kleia keeps the latest one. When Microsoft
  refuses the refresh token, the account fails with "email.auth_failed"
  until the user signs in again; when Microsoft cannot be reached, it fails
  with "email.unreachable". Its tokens are kept either way.

  Microsoft is faked on loopback, and so is the system browser: it follows
  Microsoft's redirection back to Kleia, as after the user's click. Nothing
  reaches the network.

  Background:
    Given the email module is switched on in the settings
    And Microsoft's sign-in, faked on loopback, knows the public client "kleia-entra" and the Microsoft account "alice@contoso.test"
    And the Outlook inbox of "alice@contoso.test" holds the message "Welcome to Outlook"

  Scenario: an Outlook account signs in with its client ID alone, on the tenant "common", and its address comes from Microsoft
    Given the profile of "alice@contoso.test" gives the mail address "alice.martin@contoso.test"
    When the user signs in, from the settings, the Outlook account "office" with the client "kleia-entra"
    Then the sign-in offers the address "alice.martin@contoso.test", and no token reaches the interface
    And the browser was opened once, on Microsoft's consent page of the tenant "common" for the client "kleia-entra", asking with a PKCE challenge for "offline_access", "User.Read", "Mail.Read" and "Mail.Send"
    And Microsoft gave its code once, to Kleia's loopback address on "localhost", against the verifier of that challenge, and was sent no client secret
    And Kleia's loopback address for Microsoft no longer answers
    And the Outlook account form asks for the client ID and the tenant, "common" by default, and has no client secret field
    And the configuration file and the system keychain are as they were before

  Scenario: a profile with no mail address signs in under its user principal name
    Given the profile of "alice@contoso.test" gives no mail address
    When the user signs in, from the settings, the Outlook account "office" with the client "kleia-entra"
    Then the sign-in offers the address "alice@contoso.test", and no token reaches the interface

  Scenario: a signed-in Outlook account is saved beside an IMAP one, its refresh token in the keychain only
    Given a mail server on loopback TLS, for IMAP and SMTP, with the users:
      | username        | password    |
      | alice@work.test | work-pass-2 |
    And the inbox of "alice@work.test" holds the message "Budget 2027"
    And the user added from the settings the account "work" for "alice@work.test" with the password "work-pass-2"
    And the user signed in, from the settings, the Outlook account "office" with the client "kleia-entra"
    When the user saves the Outlook account "office" with the client "kleia-entra" and the address "alice@contoso.test"
    Then the configuration file gives the Outlook account "office" the client "kleia-entra" and the address "alice@contoso.test", and no secret
    And the system keychain holds Microsoft's refresh token for "alice@contoso.test" under "module/email/accounts/office/refreshtoken", and nothing else under "module/email/accounts/office/"
    And the inbox, opened without a restart, lists "Welcome to Outlook" from the account "office"
    And the inbox, opened again, lists "Budget 2027" from the account "work"

  Scenario: expired access tokens are renewed without signing in again, and Microsoft's new refresh token is kept
    Given Microsoft's access tokens expire as soon as they are issued
    And the user signed in and saved, from the settings, the Outlook account "office" with the client "kleia-entra"
    And the user opened the inbox
    When the user opens the inbox again
    Then the inbox lists "Welcome to Outlook" from the account "office", with no account error
    And Microsoft renewed the access token at least 2 times, and the browser was opened only for the sign-in
    And the system keychain holds Microsoft's refresh token for "alice@contoso.test" under "module/email/accounts/office/refreshtoken"

  Scenario Outline: when Microsoft refuses or cannot renew the access, the account fails with its code and keeps its tokens
    Given Microsoft's access tokens expire as soon as they are issued
    And the user signed in and saved, from the settings, the Outlook account "office" with the client "kleia-entra"
    And <microsoft>
    When the user opens the inbox
    Then the inbox reports the account "office" failing with the code "<code>"
    And the system keychain still holds Microsoft's refresh token for "alice@contoso.test" under "module/email/accounts/office/refreshtoken"
    And the browser was opened once only, for the Microsoft sign-in

    Examples:
      | microsoft                                              | code              |
      | Microsoft no longer accepts the refresh token          | email.auth_failed |
      | Microsoft's token endpoint does not answer             | email.unreachable |
      | Microsoft's token endpoint answers with a server error | email.unreachable |
