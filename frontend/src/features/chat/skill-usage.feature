# language: en
@E18-9
Feature: Skills in the usage of a message
  The usage line under an answer shows the estimated share of the skills
  in its input tokens: the index of the enabled skills and the skills
  loaded so far. An answer without skills shows no such share.

  Scenario: an answer that used skills shows their share
    Given an answer of 1240 → 380 tokens for 0.02 EUR with 310 skill tokens
    When the usage line is shown in "en"
    Then it reads "1,240 → 380 tokens · €0.02 · ~310 skill tokens"

  Scenario: the share is translated
    Given an answer of 1240 → 380 tokens for 0.02 EUR with 310 skill tokens
    When the usage line is shown in "fr"
    Then it reads "1 240 → 380 tokens · 0,02 € · ~310 tokens de skills"

  Scenario: an answer without skills shows no share
    Given an answer of 1240 → 380 tokens for 0.02 EUR without skill tokens
    When the usage line is shown in "en"
    Then it reads "1,240 → 380 tokens · €0.02"
