# language: en
@E10-4
Feature: Inbox and reading view
  The "Emails" panel lists the 50 most recent messages of the inbox of every
  enabled account, merged newest first by the backend, each with its account
  and, when it is unread, the mark "Unread". Clicking a message opens it: its
  headers, its attachments (described, never downloaded), and its body.

  An email is untrusted content (ADR 0015). Its HTML is sanitized, then shown
  in a frame with an empty sandbox (no script, no form, no navigation), whose
  document starts with a Content-Security-Policy that loads nothing remote.
  Remote content is never loaded and links are inert. A message without HTML
  shows its text as plain text, outside any frame.

  Background:
    Given the account "work" holds:
      | from                    | subject          | date                 | seen |
      | Carol <carol@work.test> | Budget review    | 2026-11-20T16:45:00Z | no   |
      | Bob <bob@work.test>     | Quarterly report | 2026-11-18T09:00:00Z | yes  |
    And the account "home" holds:
      | from                  | subject         | date                 | seen |
      | Dave <dave@home.test> | Lunch on Friday | 2026-11-19T12:30:00Z | no   |

  Scenario: the inbox lists the messages of every account, newest first, with their account and unread mark
    When I open the email panel in "en"
    Then the backend is asked for 50 messages
    And the inbox lists, in order:
      | account | from  | subject          | unread |
      | work    | Carol | Budget review    | yes    |
      | home    | Dave  | Lunch on Friday  | yes    |
      | work    | Bob   | Quarterly report | no     |

  Scenario: opening an HTML message shows its headers and attachments, and its body in a sandboxed frame
    Given the message "Quarterly report" is sent to "Alice <alice@work.test>" with "contract.pdf" attached and the HTML body:
      """
      <p>Hello <b>Alice</b>, the report is attached.</p>
      """
    And I opened the email panel in "en"
    When I open the message "Quarterly report"
    Then the backend is asked for the message by the id the inbox gave it
    And the reading view shows the subject "Quarterly report", the sender "bob@work.test" and the recipient "alice@work.test"
    And the attachment "contract.pdf" is listed
    And the body is shown in a frame titled "Message content" whose sandbox is empty
    And the frame's document starts with the policy "default-src 'none'; style-src 'unsafe-inline'; img-src data:"
    And the frame shows "Hello Alice, the report is attached."
    And the reading view says "Remote content is not loaded."

  Scenario: a hostile HTML message loses every active and remote part
    Given the message "Quarterly report" has the HTML body:
      """
      <html><head>
      <base href="https://evil.test/">
      <meta http-equiv="refresh" content="0;url=https://evil.test/">
      <style>body { background: url(https://evil.test/bg.png) }</style>
      </head><body>
      <p>Hello Alice.</p>
      <script>alert("script")</script>
      <img src="x" onerror="alert('onerror')" alt="broken">
      <img src="https://tracker.test/pixel.gif" alt="pixel">
      <img src="cid:logo@acme.test" alt="logo">
      <img src="data:image/png;base64,iVBORw0KGgo=" alt="inline">
      <div style="background-image: url('https://evil.test/a.png')">styled</div>
      <a href="https://evil.test/report">the report</a>
      </body></html>
      """
    And I opened the email panel in "en"
    When I open the message "Quarterly report"
    Then the frame's content holds none of:
      | part                 |
      | script               |
      | event handler        |
      | meta refresh         |
      | base                 |
      | remote image         |
      | cid source           |
      | remote CSS url()     |
      | link address         |
    And the frame shows "Hello Alice."
    And the frame keeps the inline image "inline"
    And the link "the report" is inert and shows its address "https://evil.test/report" as its title

  Scenario: a message without HTML shows its text as plain text, outside any frame
    Given the message "Lunch on Friday" has no HTML and the text "See you <b>Friday</b> at noon."
    And I opened the email panel in "en"
    When I open the message "Lunch on Friday"
    Then the reading view shows the text "See you <b>Friday</b> at noon."
    And no frame titled "Message content" is shown

  Scenario: going back from a message returns to the inbox
    Given I opened the email panel in "en"
    And I opened the message "Budget review"
    When I click "Back"
    Then the inbox lists, in order:
      | account | from  | subject          | unread |
      | work    | Carol | Budget review    | yes    |
      | home    | Dave  | Lunch on Friday  | yes    |
      | work    | Bob   | Quarterly report | no     |

  Scenario: refreshing reloads the inbox
    Given I opened the email panel in "en"
    And a new message "Flight confirmation" from "Erin <erin@home.test>" arrives on "home" at "2026-11-21T07:00:00Z", unread
    When I click "Refresh"
    Then the backend was asked for the inbox 2 times
    And the inbox lists, in order:
      | account | from  | subject             | unread |
      | home    | Erin  | Flight confirmation | yes    |
      | work    | Carol | Budget review       | yes    |
      | home    | Dave  | Lunch on Friday     | yes    |
      | work    | Bob   | Quarterly report    | no     |

  Scenario: without any configured account, the panel points to the user guide
    Given the backend refuses the inbox with the code "email.no_account"
    When I open the email panel in "en"
    Then the panel says "No email account is configured" and names the user guide page "Configuration"
    And no message is listed

  Scenario: an account that does not answer is named in a banner, the others are listed
    Given the account "home" does not answer, with the code "email.unreachable"
    When I open the email panel in "en"
    Then a banner names the account "home"
    And the inbox lists, in order:
      | account | from  | subject          | unread |
      | work    | Carol | Budget review    | yes    |
      | work    | Bob   | Quarterly report | no     |

  Scenario: when every account fails, an error is shown with a way to refresh
    Given the account "home" does not answer, with the code "email.unreachable"
    And the account "work" does not answer, with the code "email.auth_failed"
    When I open the email panel in "en"
    Then an error is shown, naming the accounts "home" and "work"
    And no message is listed
    And "Refresh" is offered
