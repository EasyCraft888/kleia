# language: en
@E20-3
Feature: Chatting with the sandboxed local model
  A conversation on the sandboxed provider goes through the usual agent loop.
  Kleia starts the model's process when the conversation sends its first
  message, keeps it for the next ones, and stops it when the conversation
  moves to another provider. The model only answers; the tools it asks for run
  in the host, through the security core. The process and the sandbox are
  replaced by a fake sandbox and a fake llama-server that answers on a unix
  socket: no process is spawned and nothing leaves the machine.

  Background:
    Given a sandboxed provider "sandboxed" with the model file "/models/qwen3.gguf" and the executable "/opt/llama/llama-server"
    And a provider "lmstudio" of kind "openai" offering the model "qwen3-32b"
    And the host tool "notes.search" answering "3 notes"
    And a conversation on the model "qwen3.gguf" of the provider "sandboxed"

  Scenario: a tool call of the sandboxed model is run by the host and its result goes back to the model
    Given the sandboxed model asks for the tool "notes.search" with the arguments {"q":"budget"}, then answers "Found it."
    When the user sends "What did I note about the budget?" and waits for the answer
    Then the host ran the tool "notes.search" with the arguments {"q":"budget"}
    And the model's last request carries the tool result "3 notes"
    And the conversation ends with the answer "Found it."

  Scenario: two messages in one conversation start the process once
    Given the sandboxed model answers "Found it." to every message
    When the user sends "Hello" and waits for the answer
    And the user sends "And again" and waits for the answer
    Then the model answered 2 requests
    And the sandbox recorded 1 start
    And the recorded start runs the executable "/opt/llama/llama-server" with the model "/models/qwen3.gguf"

  Scenario: switching the conversation to another provider stops the process
    Given the sandboxed model answers "Found it." to every message
    And the user sent "Hello" and waited for the answer
    When the user switches the conversation to the model "qwen3-32b" of the provider "lmstudio"
    Then the sandbox recorded 1 stop

  Scenario: a missing executable does not start the model
    Given the sandbox refuses to start with the error code "sandbox.executable_missing"
    When the user tries to send "Hello"
    Then the send is refused with the error code "sandbox.executable_missing"
    And no request reached the model
    And the sandboxed conversation holds no message
