# language: en
@E10-1
Feature: Secure IMAP connection
  Kleia reads a mailbox over IMAP, and only over an encrypted connection:
  implicit TLS, the default, or STARTTLS. A certificate the system does not
  trust, or a STARTTLS server that does not offer encryption, stops the
  connection before the password is sent: there is no plaintext fallback and
  no way to skip certificate verification. The password is read from the
  secret store by reference on each call, and never appears in an error.

  Background:
    Given the IMAP account "alice@example.test" whose password is stored under "email/work"
    And the inbox holds the messages:
      | from                   | subject          | date                 | seen | attachment |
      | Bob <bob@example.test> | Quarterly report | 2026-11-20T09:00:00Z | no   | no         |

  Scenario: the inbox is read over STARTTLS
    Given a STARTTLS IMAP server with a trusted certificate
    And the account uses "starttls" security
    When the user lists the inbox
    Then the list shows the message "Quarterly report"

  Scenario: a certificate the system does not trust is refused
    Given an implicit TLS IMAP server whose certificate is not trusted
    When the user lists the inbox
    Then the connection is refused as insecure
    And the server received no login

  Scenario: a server that does not offer STARTTLS is never used in plaintext
    Given a plaintext IMAP server that does not offer STARTTLS
    And the account uses "starttls" security
    When the user lists the inbox
    Then the connection is refused as insecure
    And the server received no login

  Scenario: wrong credentials are refused without revealing the password
    Given an implicit TLS IMAP server with a trusted certificate
    And the secret "email/work" holds a wrong password
    When the user lists the inbox
    Then the login is refused
    And the error does not reveal the password
