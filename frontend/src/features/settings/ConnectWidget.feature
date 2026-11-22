# language: en
@E10-7
Feature: Signing a Gmail account in from its form
  The form of a Gmail account asks for the client ID and the client secret
  the user created in their own Google Cloud console, then offers "Sign in
  with Google" (ADR 0028). The address is the one Google reports: it is
  shown, never typed. The account cannot be saved before it is signed in.
  A sign-in belongs to the form and to the client it was made with:
  changing the client ID or closing the form discards it. An account
  already signed in shows its address and offers to sign in again.

  The form of an Outlook account asks for the client ID of the app the user
  registered in their own Microsoft Entra admin center, and no client
  secret: Kleia is a public client there (E10-8). It offers "Sign in with
  Microsoft".

  The form of an Apple Mail account asks for nothing to type (E10-9). It
  says, next to "Connect to Mail", that Mail will open and that macOS will
  ask whether Kleia may control it; then it lists the accounts of Mail with
  their addresses, to pick one. When macOS refused, the error tells where to
  allow Kleia again. A kind not available on this computer is not offered
  for a new account.

  The form of a classic Outlook account, on Windows, asks for nothing to
  type either (E10-12). It explains, next to "Connect to Outlook", that
  Outlook may warn that a program is trying to access it, and that Kleia
  needs the user to allow it; nothing is asked of Outlook before the click.

  Background:
    Given the Emails module offers the kinds "imap_smtp" and "gmail", with the IMAP account "work" and the Gmail account "perso" signed in as "alice@gmail.test"
    And Google's sign-in, through the backend, answers with the address "alice.martin@gmail.test"

  Scenario: a new Gmail account signs in, shows its address read-only, then is saved
    When I open the Emails page
    And I start adding a "Gmail" account "home" with the client ID "kleia-desktop" and the client secret "client-secret-1"
    Then "Save" is disabled
    And no address can be typed
    When I click "Sign in with Google"
    Then the backend is asked to sign "home" in, of kind "gmail", with the client ID "kleia-desktop" and the client secret "client-secret-1"
    And the form shows "Signed in as alice.martin@gmail.test"
    And the address shown cannot be edited
    When I save the account
    Then the account "home" of kind "gmail" is sent to the backend with the client ID "kleia-desktop" and the address "alice.martin@gmail.test"

  Scenario: a refused sign-in shows its error, and the button can be clicked again
    Given Google's sign-in, through the backend, fails with "email.sign_in_denied"
    When I open the Emails page
    And I start adding a "Gmail" account "home" with the client ID "kleia-desktop" and the client secret "client-secret-1"
    And I click "Sign in with Google"
    Then the error of "email.sign_in_denied" for the account "home" is shown
    And "Sign in with Google" is enabled
    And "Save" is disabled

  Scenario: changing the client ID after signing in discards the sign-in
    When I open the Emails page
    And I start adding a "Gmail" account "home" with the client ID "kleia-desktop" and the client secret "client-secret-1"
    And I click "Sign in with Google"
    And I change the client ID to "other-client"
    Then the form no longer shows "Signed in as alice.martin@gmail.test"
    And the backend is told to discard the sign-in of "home"
    And "Save" is disabled

  Scenario: closing the form after signing in discards the sign-in
    When I open the Emails page
    And I start adding a "Gmail" account "home" with the client ID "kleia-desktop" and the client secret "client-secret-1"
    And I click "Sign in with Google"
    And I close the form with "Cancel"
    Then the backend is told to discard the sign-in of "home"
    And no account was saved

  Scenario: a Gmail account already signed in shows its address and offers to sign in again
    When I open the Emails page
    And I edit the account "perso"
    Then the form shows "Signed in as alice@gmail.test"
    And it offers "Sign in again"
    And "Save" is enabled

  Scenario: the sign-in of a Gmail account is shown in French
    When the Emails page is shown in "fr"
    And I edit the account "perso" with "Modifier"
    Then the form shows "Connecté en tant que alice@gmail.test"
    And it offers "Se reconnecter"

  @E10-8
  Scenario: an Outlook account signs in with Microsoft, with no client secret to type
    Given the Emails module also offers the kind "outlook"
    And Microsoft's sign-in, through the backend, answers with the address "alice@contoso.test"
    And I opened the Emails page and started adding an "Outlook" account "office" with the client ID "kleia-entra"
    When I click "Sign in with Microsoft"
    Then the backend is asked to sign "office" in, of kind "outlook", with the client ID "kleia-entra" and no client secret
    And the form shows "Signed in as alice@contoso.test"
    And the form has no "Client secret" field

  @E10-9
  Scenario: an Apple Mail account explains the permission, connects to Mail and saves the Mail account picked
    Given the Emails module also offers the kind "apple_mail"
    And Mail, through the backend, answers with the accounts "alice@icloud.test" and "alice@home.test"
    And I opened the Emails page and started adding an "Apple Mail" account "mac"
    When I click "Connect to Mail"
    Then the form shows "Mail will open and macOS will ask whether Kleia may control it"
    And the backend is asked to connect "mac", of kind "apple_mail", with nothing typed
    And the form offers to pick "alice@icloud.test" or "alice@home.test"
    When I pick "alice@home.test"
    And I save the account
    Then the account "mac" of kind "apple_mail" is sent to the backend with the Mail account of "alice@home.test" and its address

  @E10-9
  Scenario: in French, a refused permission tells where to allow Kleia to control Mail again
    Given the Emails module also offers the kind "apple_mail"
    And Mail, through the backend, fails with "email.automation_denied"
    When the Emails page is shown in "fr"
    And I start adding, in French, an Apple Mail account "mac"
    Then the form shows, in French, that Mail will open and macOS will ask for the permission
    When I click, in French, the button that connects to Mail
    Then the French error of "email.automation_denied" for the account "mac" is shown, and it points to "Automatisation"
    And in English, that error points to "Privacy & Security" and "Automation"

  @E10-9
  Scenario: a kind not available on this computer is not offered for a new account, and its account is still listed
    Given the Emails module also offers the kind "apple_mail", not available on this computer, with the account "mac"
    When I open the Emails page
    And I start adding an account
    Then the kinds offered are "Mail server (IMAP and SMTP)" and "Gmail", not "Apple Mail"
    And the account "mac" is still listed

  @E10-12
  Scenario: in French, a classic Outlook account explains Outlook's programmatic-access warning next to the button that connects to Outlook
    Given the Emails module also offers the kind "outlook_classic"
    And the Emails page is shown in "fr"
    When I start adding, in French, a classic Outlook account "pc"
    Then the form shows, in French, that Outlook may warn that a program is trying to access it
    And it offers, in French, the button "Connect to Outlook"
    And the backend was not asked to connect yet
