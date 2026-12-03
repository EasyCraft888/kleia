# language: en
@F7-3
Feature: Approval of a scripted page from a contaminated conversation
  A page that holds script, written by a contaminated conversation, is
  confirmed one call at a time. Kleia says why in its own words: the page
  contains script, and the conversation has read external content. These
  statements are Kleia's, translated from codes, never a model's summary;
  the dialog also names the script it found. Only "Yes, this time" and
  refuse are offered (ADR 0088).

  Scenario: Kleia says why it asks and names the script it found
    Given a pending validation of the page "game.html", escalated because it has script and the conversation is contaminated, with the script "onclick, javascript:"
    Then the dialog says "This page contains script: it will run when you open the page."
    And the dialog says "This conversation has read external content, which may have written that script."
    And the dialog names the script found "onclick, javascript:"

  Scenario: only "yes, this time" is offered, besides refusing
    Given a pending validation of the page "game.html", escalated because it has script and the conversation is contaminated, with the script "script"
    Then the only choice reads "Yes, this time"
    And neither "For this session" nor "Yes, always, even in contaminated conversations" is offered
    And the user can refuse
