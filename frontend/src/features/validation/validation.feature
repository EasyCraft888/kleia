# language: en
@E7-6
Feature: Validation dialog
  An action set to "Ask", or any action of a tainted conversation, waits for
  the user's answer in a dialog: the action in plain language, its call
  chain and the reason. No answer, no execution. A tainted conversation has
  its own choices (contaminated-approval.feature, ADR 0079).

  Scenario: an action set to Ask is described in plain language
    Given a pending validation of "email.send" to "Julien Morel", set to Ask
    Then the dialog is titled "Send an email to Julien Morel"
    And the call chain reads "Assistant" then "email.send"
    And the reason says "email.send" is set to Ask

  Scenario: approve for this session
    Given a pending validation of "email.send" to "Julien Morel", set to Ask
    When I choose "For this session" and click "Approve and send"
    Then the validation is answered "approved" for the scope "session"

  Scenario: refuse with a note for the model
    Given a pending validation of "email.send" to "Julien Morel", set to Ask
    When I write the note "Not to Julien" and click "Refuse"
    Then the validation is answered "rejected" with the note "Not to Julien"

  Scenario: Esc refuses
    Given a pending validation of "email.send" to "Julien Morel", set to Ask
    When I press Esc
    Then the validation is answered "rejected"

  @E37-1
  Scenario: an action asked by a sub-agent names it in the call chain
    Given a pending validation of "notes.create" asked by the sub-agent "research"
    Then the call chain reads "Assistant", "sub-agent “research”" then "notes.create"

  @E37-1
  Scenario: the sub-agent in the call chain is translated
    Given a pending validation of "notes.create" asked by the sub-agent "research", shown in "fr"
    Then the call chain reads "Assistant", "sous-agent « research »" then "notes.create"

  @E2-9
  Scenario: in a tainted conversation, approving once needs no second click
    Given a pending validation of "files.write" in a tainted conversation
    When I click "Approve"
    Then the validation is answered "approved" for the scope "once"

  @E2-9
  Scenario: a tool set to Ask in a tainted conversation is flagged as tainted
    Given a pending validation of "notes.create", set to Ask, in a tainted conversation
    Then the reason says the conversation contains external content

  @E2-9
  Scenario: an action offered "once" only cannot be approved for the session
    Given a pending validation of "email.send" offered "once" only
    Then "For this session" is disabled

  Scenario: uncheck files to keep them
    Given a pending deletion of "a.txt" weighing 1000000 bytes and "b.txt" weighing 800000 bytes
    Then the dialog is titled "Delete 2 files (1.8 MB)"
    When I uncheck "b.txt"
    Then the summary reads "1 file kept"
    When I click "Delete 1 file"
    Then the validation is answered "approved" with only "a.txt" left to delete

  Scenario: two pending validations are counted
    Given two pending validations
    Then the dialog shows "1 of 2 pending"

  Scenario: the dialog is translated
    Given a pending validation of "email.send" to "Julien Morel", shown in "fr"
    Then the dialog is titled "Envoyer un email à Julien Morel"
    And the buttons read "Refuser" and "Approuver et envoyer"

  @E7-10
  Scenario: a tool without a dedicated view has its arguments in a generated form
    Given a pending validation of "tasks.create" whose schema has a "title" text field, with the title "Send the agenda"
    When I change the field "title" to "Send the agenda to Claire" and click "Approve"
    Then the validation is answered "approved" with the edited title "Send the agenda to Claire"

  @E10-5
  Scenario: the recipients, subject and body of an email draft are edited before approving
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", with the subject "Lunch" and the body "See you on Friday."
    When I edit the draft as follows and click "Approve and send":
      | field   | value                                  |
      | To      | carol@example.test; dave@example.test  |
      | Cc      | erin@example.test                      |
      | Bcc     | frank@example.test                     |
      | Subject | Lunch on Saturday                      |
      | Message | See you on Saturday.                   |
    Then the validation is answered "approved" with the edited email:
      """
      {"account": "work", "to": ["carol@example.test", "dave@example.test"], "cc": ["erin@example.test"], "bcc": ["frank@example.test"], "subject": "Lunch on Saturday", "body": "See you on Saturday."}
      """

  @E10-5
  Scenario: an invalid address is pointed out and blocks the approval
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", with the subject "Lunch" and the body "See you on Friday."
    When I change the field "To" of the draft to "bob@example.test, not-an-address"
    Then the field "To" is marked invalid with the message "Not a valid email."
    And "Approve and send" is disabled

  @E10-5
  Scenario: a draft without any recipient cannot be approved
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", with the subject "Lunch" and the body "See you on Friday."
    When I clear the field "To" of the draft
    Then the draft says it has no recipient
    And "Approve and send" is disabled

  @E10-5
  Scenario: the sender address is shown and cannot be edited
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", with the subject "Lunch" and the body "See you on Friday."
    Then the draft shows "From" "alice.martin@work.test", read-only
    And the fields "To", "Cc", "Bcc", "Subject" and "Message" can be edited

  @E10-5
  Scenario: the email draft is translated
    Given a pending email draft from "alice.martin@work.test" to "bob@example.test", shown in "fr"
    Then the draft shows "De" "alice.martin@work.test", read-only
    And the fields "À", "Cc", "Cci", "Objet" and "Message" can be edited

  @E10-10
  Scenario: a reply draft shows, read-only, the message it answers
    Given a pending email reply to "Bob Martin" about "Lunch on Friday", received 2026-11-20T12:00:00Z
    Then the draft shows the read-only line "In reply to Bob Martin — Lunch on Friday — Nov 20, 2026"

  @E10-10
  Scenario: the original's sender and subject are shown as plain text
    Given a pending email reply to "<b>Bob</b>" about "[Lunch](https://evil.test) on **Friday**", received 2026-11-20T12:00:00Z
    Then the draft shows the read-only line "In reply to <b>Bob</b> — [Lunch](https://evil.test) on **Friday** — Nov 20, 2026"
    And the draft shows no link

  @E10-10
  Scenario: the reply line is translated
    Given a pending email reply to "Bob Martin" about "Lunch on Friday", received 2026-11-20T12:00:00Z, shown in "fr"
    Then the draft shows the read-only line "En réponse à Bob Martin — Lunch on Friday — 20 nov. 2026"

  @E8-2
  Scenario: a deletion asked by the files module lists its paths
    Given a pending deletion of the paths "notes/meeting.txt" and "old"
    Then the dialog is titled "Delete 2 files"
    And "notes/meeting.txt" and "old" are listed, checked, to be deleted

  @E8-2
  Scenario: creating a file is described in plain language
    Given a pending creation of the file "plans/agenda.md"
    Then the dialog is titled "Create the file plans/agenda.md"

  @E8-2
  Scenario: moving a file is described in plain language
    Given a pending move of "draft.md" to "archive/draft.md"
    Then the dialog is titled "Move draft.md to archive/draft.md"

  @E8-3
  Scenario: the confirmation of a deletion lists every file concerned
    Given a pending deletion of 12 files named "report-{n}.txt"
    Then the dialog is titled "Delete 12 files"
    And each of the 12 files is listed, checked, to be deleted

  @E13-27
  Scenario: a model's summary of the script is shown above it, with a warning
    Given a pending script "find ~/Downloads -size +1G -delete" summarized as "Deletes every file over 1 GB in Downloads."
    Then the summary reads "Deletes every file over 1 GB in Downloads."
    And the summary warns that a model wrote it and that the script below is what runs
    And the command line reads 'find ~/Downloads -size +1G -delete'

  @E13-27
  Scenario: while the summary is being written, the dialog says so and can be answered
    Given a pending script "ls -la" whose summary is being written
    Then the summary says it is being written
    And "Approve" is enabled

  @E13-27
  Scenario: without a summary, the script is shown alone
    Given a pending script "ls -la" with no summary
    Then no summary is shown

  @F16-6
  Scenario: a script is shown whole, with its folder, its sandbox and its network
    Given a pending script "ls -la; rm -rf build" in "/Users/me/work" sandboxed by "sandbox-exec" with the network "off"
    Then the command line reads 'ls -la; rm -rf build'
    And the folder reads "/Users/me/work"
    And the sandbox reads "sandbox-exec"
    And the network reads "Cut off"

  @F16-6
  Scenario: a script with no sandbox says it runs with all the user's rights
    Given a pending script "curl -s https://example.com" in "/Users/me/work" sandboxed by "none" with the network "on"
    Then the sandbox reads "None: the script runs with all your rights"
    And the network reads "Allowed"

  @F16-6
  Scenario: the sandbox and the network of a script are translated
    Given a pending script "ls" in "/Users/me/work" sandboxed by "none" with the network "off", shown in "fr"
    Then the row "Bac à sable" reads "Aucun : le script s’exécute avec tous vos droits"
    And the row "Réseau" reads "Coupé"

  @F16-6
  Scenario: a character of a script that would not show is written as its code point
    Given a pending script "echo done # <RLO> ; rm -rf ~ <LRI>" whose <RLO> is a right-to-left override and <LRI> a left-to-right isolate
    Then the command line reads 'echo done # \u{202E} ; rm -rf ~ \u{2066}'
    And "\u{202E}" and "\u{2066}" are marked in the command line
    And the command line holds no bidi control

  @F16-3
  Scenario: a GitHub API call shows its method and its path
    Given a pending "gh.write" call "gh api repos/acme/site/issues/7 -X PATCH -f state=closed" with the method "PATCH" and the path "repos/acme/site/issues/7"
    Then the row "Method" reads "PATCH"
    And the row "Path" reads "repos/acme/site/issues/7"

  @F16-3
  Scenario: the method and the path of an API call are translated
    Given a pending "gh.write" call "gh api repos/acme/site/issues/7 -X PATCH -f state=closed" with the method "PATCH" and the path "repos/acme/site/issues/7", shown in "fr"
    Then the row "Méthode" reads "PATCH"
    And the row "Chemin" reads "repos/acme/site/issues/7"

  @E27-2
  Scenario: an action outside the constraints of its rule says so
    Given a pending validation of "files.create" outside the constraints of its rule
    Then the reason says the action is outside what the permissions set for "files.create"
    And "For this session" can be chosen
