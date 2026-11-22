# language: en
@E10-10
Feature: Replying to an email
  The assistant replies to an email it has read: email.send takes, in
  inReplyTo, the id the listing or the reading gave for the original
  message. Before the approval is asked, Kleia looks the original's headers
  up once, read only, and prepares the reply so that it lands in the
  recipient's existing thread: In-Reply-To names the original's Message-ID;
  References holds the original's References followed by its Message-ID, 20
  ids at most (the first one and the 19 most recent); the subject starts with
  "Re: ", unless it already starts with "Re:" in any case. The threading is
  Kleia's: the model never writes it.

  A reply leaves from the account the original was received on, even when
  the user has several accounts and the model names none; naming another
  account is refused. A reply is still an email to confirm: the approval
  window shows it as a reply to the original, with the original's sender,
  subject and date. Neither the original it answers nor its threading can be
  changed in the window, and what the user approves is what is sent, even if
  the original was deleted since.

  An original that can no longer be found is refused before anything is
  asked.

  Background:
    Given the email module is enabled
    And the email account "work" for "alice@work.test" holds the message "Lunch on Friday" from "Bob <bob@example.test>", dated 2026-11-20T10:00:00+01:00, with the headers:
      | header     | value                                         |
      | Message-ID | <lunch-3@example.test>                        |
      | References | <lunch-1@example.test> <lunch-2@example.test> |
    And the account "work" sends as "alice.martin@work.test" through an SMTP server over TLS
    And the email sender's clock reads 2026-11-21T08:00:00Z

  Scenario: a reply lands in the original's thread, and so does its copy in the Sent folder
    Given the account "work" has the mailboxes "Sent"
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.read | the message "Lunch on Friday"                                                                                         |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then an approval was asked for "email.send" only
    And the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "bob@example.test"
    And the sent message has the headers:
      | header      | value                                                                |
      | Subject     | Re: Lunch on Friday                                                  |
      | In-Reply-To | <lunch-3@example.test>                                               |
      | References  | <lunch-1@example.test> <lunch-2@example.test> <lunch-3@example.test> |
    And the copy saved in "Sent" has the headers:
      | header      | value                                                                |
      | Subject     | Re: Lunch on Friday                                                  |
      | In-Reply-To | <lunch-3@example.test>                                               |
      | References  | <lunch-1@example.test> <lunch-2@example.test> <lunch-3@example.test> |

  Scenario Outline: a subject that already starts with "Re:" is not prefixed again
    Given the model calls, one after the other:
      | tool       | arguments                                                                                                       |
      | email.list | {}                                                                                                              |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "<subject>", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" succeeds
    And the sent message has the headers:
      | header  | value     |
      | Subject | <subject> |

    Examples:
      | subject             |
      | Re: Lunch on Friday |
      | RE: Lunch on Friday |
      | re:Lunch on Friday  |

  Scenario: a reply deep in a long thread keeps the first id and the 19 most recent
    # <r{1..20}@thread.test> stands for the 20 ids <r1@thread.test> to <r20@thread.test>, in order.
    Given the email account "work" for "alice@work.test" holds the message "Budget, round 21" from "Carol <carol@example.test>", dated 2026-11-20T11:00:00Z, with the headers:
      | header     | value                  |
      | Message-ID | <r21@thread.test>      |
      | References | <r{1..20}@thread.test> |
    And the model calls, one after the other:
      | tool       | arguments                                                                                                           |
      | email.list | {}                                                                                                                  |
      | email.send | a reply to "Budget, round 21" with {"to": ["carol@example.test"], "subject": "Budget, round 21", "body": "Agreed."} |
    When the user asks Kleia "Tell Carol I agree"
    Then the call to "email.send" succeeds
    And the sent message has the headers:
      | header      | value                                                     |
      | In-Reply-To | <r21@thread.test>                                         |
      | References  | <r1@thread.test> <r{3..20}@thread.test> <r21@thread.test> |

  Scenario: the approval shows the email as a reply to the original
    Given the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then an approval was asked for "email.send" only
    And nothing had reached the SMTP server when the approval was asked
    And the approval for "email.send" opens the email draft view
    And the approval for "email.send" shows the subject "Re: Lunch on Friday"
    And the approval for "email.send" shows a reply to "Bob", about "Lunch on Friday", sent 2026-11-20T09:00:00Z

  Scenario: with several accounts, a reply naming none leaves from the original's account
    Given the email account "home" for "alice@home.test" holds the message "Old photos" from "Erin <erin@home.test>", dated 2026-11-17T08:00:00Z, with the headers:
      | header     | value              |
      | Message-ID | <photos@home.test> |
    And the account "home" sends as "alice@home.test" through an SMTP server over TLS
    And the model calls, one after the other:
      | tool       | arguments                                                                                                   |
      | email.list | {}                                                                                                          |
      | email.send | a reply to "Old photos" with {"to": ["erin@home.test"], "subject": "Old photos", "body": "Lovely, thanks!"} |
    When the user asks Kleia "Thank Erin for the photos"
    Then the approval for "email.send" shows the account "home"
    And the approval for "email.send" shows the sender address "alice@home.test"
    And the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice@home.test" to "erin@home.test"
    And the sent message has the headers:
      | header      | value              |
      | In-Reply-To | <photos@home.test> |

  Scenario: a reply naming another account than the original's is refused before any approval
    Given the email account "home" for "alice@home.test" holds the message "Old photos" from "Erin <erin@home.test>", dated 2026-11-17T08:00:00Z, with the headers:
      | header     | value              |
      | Message-ID | <photos@home.test> |
    And the account "home" sends as "alice@home.test" through an SMTP server over TLS
    And the model calls, one after the other:
      | tool       | arguments                                                                                                                                |
      | email.list | {}                                                                                                                                       |
      | email.send | a reply to "Lunch on Friday" with {"account": "home", "to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" is refused as invalid, naming the argument "account"
    And no approval was asked
    And the SMTP server received nothing

  Scenario: an original deleted before the reply is refused before any approval
    Given the message "Lunch on Friday" of the account "work" is deleted from the server before the model replies
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" is refused as invalid because the original message is not found
    And no approval was asked
    And the SMTP server received nothing
    And the journal records "email.send" as "none" with the outcome "not_run"

  Scenario: a threading written by the model is refused before any approval
    Given the model calls, one after the other:
      | tool       | arguments                                                                                                                                                                                                  |
      | email.list | {}                                                                                                                                                                                                         |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is.", "thread": {"inReplyTo": "<forged@evil.test>", "references": ["<forged@evil.test>"]}} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" is refused as invalid, naming the argument "thread"
    And no approval was asked
    And the SMTP server received nothing
    And the model was told, in the arguments of "email.send", never to set "thread"

  Scenario Outline: an approved reply whose original or threading was changed is refused, and nothing is sent
    Given the user approves the reply after <change>
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then an approval was asked for "email.send" only
    And the call to "email.send" is refused as invalid, naming the argument "<argument>"
    And the SMTP server received nothing
    And the journal records "email.send" as "approved" with the outcome "not_run"

    Examples:
      | change                                              | argument  |
      | changing "inReplyTo" to "work:v1.1.1.INBOX"         | inReplyTo |
      | changing "thread.inReplyTo" to "<forged@evil.test>" | thread    |
      | removing "thread"                                   | thread    |

  Scenario: an original deleted after the approval does not stop the reply, sent as approved
    Given the message "Lunch on Friday" of the account "work" is deleted from the server while the user approves the reply
    And the model calls, one after the other:
      | tool       | arguments                                                                                                             |
      | email.list | {}                                                                                                                    |
      | email.send | a reply to "Lunch on Friday" with {"to": ["bob@example.test"], "subject": "Lunch on Friday", "body": "Friday it is."} |
    When the user asks Kleia "Tell Bob Friday is fine"
    Then the call to "email.send" succeeds
    And the SMTP server received one message, sent by "alice.martin@work.test" to "bob@example.test"
    And the sent message has the headers:
      | header      | value                                                                |
      | Subject     | Re: Lunch on Friday                                                  |
      | In-Reply-To | <lunch-3@example.test>                                               |
      | References  | <lunch-1@example.test> <lunch-2@example.test> <lunch-3@example.test> |
