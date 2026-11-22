# language: en
@E16-9
Feature: Six-target builds with the embedded runtime
  Kleia ships on darwin, linux and windows, in amd64 and arm64. Each build
  embeds the llama-server of its own target, pinned and checked by
  SHA-256. A small check program, llamacheck, embeds the runtime like Kleia
  does without the desktop toolchain, so every target is built from one
  machine, and run on each system CI offers.

  Scenarios that download an archive or the model need the network and are
  tagged @network; CI runs them in the "llama-server targets" job. The
  "embedded runtime" jobs run llamacheck and the real-server test on each
  system, outside these scenarios.

  Scenario: an archive is pinned for each of the six targets
    Then a llama.cpp archive is pinned, with its SHA-256, for exactly:
      | darwin_amd64  |
      | darwin_arm64  |
      | linux_amd64   |
      | linux_arm64   |
      | windows_amd64 |
      | windows_arm64 |

  Scenario: a target without a pinned archive still builds, without a runtime
    When llamacheck is built for "freebsd/amd64"
    Then the build succeeds

  @network
  Scenario Outline: <target> builds with its own embedded llama-server
    When the payload of "<target>" is fetched
    And llamacheck is built for "<target>"
    Then the build succeeds
    And the executable embeds the payload of "<target>" and no other

    Examples:
      | target        |
      | darwin/amd64  |
      | darwin/arm64  |
      | linux/amd64   |
      | linux/arm64   |
      | windows/amd64 |
      | windows/arm64 |

  @network
  Scenario: on this system, the embedded server starts and answers an embedding request
    When the payload of this system is fetched
    And llamacheck runs with the pinned model
    Then it reports 2 sentences embedded, in 768 dimensions
