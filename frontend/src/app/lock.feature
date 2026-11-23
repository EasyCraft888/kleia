# language: en
@E21-5
Feature: Local unlock screen and lock settings
  Kleia asks the owner of this machine to unlock it. Before anything of the
  shell is shown, the window reads the lock: never asked, it offers the
  one-time choice; locked, it shows the passphrase form and nothing else;
  open or unlocked, it shows the shell. The owner locks from the sidebar and
  manages the lock from the settings. The interface rereads the lock after
  each of its own actions. The wait imposed after wrong attempts comes from
  the backend; the form does not submit before it has elapsed.

  Scenario: undecided state shows the choice and nothing of the shell
    Given Kleia has never asked whether to lock this machine
    When Kleia starts
    Then I am offered to "Set a passphrase" or to "Leave Kleia unlocked"
    And nothing of the shell is shown
    And no conversation has been read

  Scenario: a locked Kleia shows the unlock form and not the conversation
    Given the conversation "Budget Q1" holds the message "What is the Q1 budget?"
    And Kleia is locked behind the passphrase "correct horse"
    When Kleia starts
    Then the unlock form asks for the passphrase
    And nothing of the shell is shown
    And the message "What is the Q1 budget?" is not shown
    And no conversation has been read

  Scenario: the wait after wrong attempts blocks the form until it has elapsed
    Given Kleia is locked behind the passphrase "correct horse"
    And my last attempt was answered with a wait of 2 seconds
    When I submit the passphrase "correct horse" 1 second later
    Then no unlock attempt is sent
    And the unlock form still shows the wait
    And the "Unlock" button is available again once 2 seconds have elapsed

  Scenario: locking from the sidebar replaces the shell with the unlock screen
    Given Kleia is unlocked and the conversation "Budget Q1" is answering "What is the Q1 budget?"
    When I lock Kleia from the sidebar
    Then Kleia is locked
    And the unlock form asks for the passphrase
    And nothing of the shell is shown
    And the message "What is the Q1 budget?" is not shown

  Scenario: the lock is turned on from the settings of an open Kleia
    Given Kleia was left unlocked and I have opened the Lock section of the settings
    When I turn the lock on with the passphrase "correct horse" confirmed
    Then the passphrase "correct horse" protects Kleia
    And the unlock form asks for the passphrase
    And nothing of the shell is shown

  Scenario: the passphrase is changed from the settings
    Given Kleia is unlocked behind the passphrase "correct horse" and I have opened the Lock section of the settings
    When I change the passphrase "correct horse" to "battery staple" confirmed
    Then the passphrase "battery staple" protects Kleia
    And Kleia stays unlocked on the Lock section of the settings

  Scenario: the lock is turned off from the settings
    Given Kleia is unlocked behind the passphrase "correct horse" and I have opened the Lock section of the settings
    When I turn the lock off with the passphrase "correct horse"
    Then no passphrase protects Kleia
    And the Lock section offers to turn the lock on
    And the sidebar no longer offers to lock Kleia
