# language: en
@E13-14
Feature: Python tool, a script run in a sandboxed CPython
  With the Python module enabled, the assistant can run a Python script
  with python.run: the tool to prefer over bash for calculations and data
  processing. The script runs in CPython compiled to WASI, inside Kleia,
  with the standard library only. It sees no folder of this computer and
  has no network: only a private /tmp, whose files are discarded when the
  script ends, which the model is told in one line. A script stops at
  256 MiB of memory and at the time limit of the call (60 s), and the user
  can stop it. python.run runs without asking, and what it prints does not
  taint the conversation: the script is the model's own, and reads nothing
  from outside.

  The scenarios run the real Command and registry over the real embedded
  Python runtime, offline. The time limit scenario gives python.run a
  shorter limit than its 60 s.

  Scenario: python.run prints the sum of a CSV column built in the script
    When the model runs the Python script:
      """
      import csv, io
      rows = io.StringIO("city,amount\nLyon,120.50\nNantes,79.25\nLille,300.25\n")
      total = sum(float(row["amount"]) for row in csv.DictReader(rows))
      print(f"total: {total:.2f}")
      """
    Then the Python call succeeds
    And the model receives "total: 500.00" from Python
    And no confirmation was asked for the Python script
    And the Python call leaves the conversation untainted
    And the journal keeps the Python script, the exit code "0" and the size of its output

  Scenario Outline: the script cannot read a file of this computer through <way>
    Given a file "secret.txt" of this computer holds "the launch codes"
    When the model runs the Python script:
      """
      import os
      try:
          <open>
          print("read:", f.read())
      except Exception as e:
          print("refused:", type(e).__name__)
      """
    Then the Python call succeeds
    And the model receives "refused:" from Python
    And the model does not receive "the launch codes" from Python

    Examples:
      | way                                   | open                                                                              |
      | its absolute path                     | f = open("${host:secret.txt}")                                                    |
      | a relative path climbing out of /tmp  | os.chdir("/tmp"); f = open("../" * 64 + "${host:secret.txt}".lstrip("/"))         |
      | a symbolic link made in /tmp          | os.symlink("${host:secret.txt}", "/tmp/link"); f = open("/tmp/link")              |

  Scenario: the script cannot open a socket
    Given a server of this computer listens for connections
    When the model runs the Python script:
      """
      try:
          import socket
          s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
          s.connect(("127.0.0.1", ${listener.port}))
          print("connected")
      except Exception as e:
          print("refused:", type(e).__name__)
      """
    Then the Python call succeeds
    And the model receives "refused:" from Python
    And the model does not receive "connected" from Python
    And the server of this computer received no connection

  Scenario: a script that needs more than 256 MiB of memory is stopped
    When the model runs the Python script:
      """
      data = bytearray(300 * 1024 * 1024)
      print("allocated", len(data))
      """
    Then the Python call ends with "failed" and the code "python.memory_limit", with the limit "256"
    And the model does not receive "allocated" from Python

  Scenario: a script that runs past the time limit is stopped
    Given python.run stops a call after 3 seconds
    When the model runs the Python script:
      """
      while True:
          pass
      """
    Then the Python call ends with "timeout" and the code "tool.timeout"
    And the journal records the Python call with the outcome "timeout"

  Scenario: the user stops the conversation while a script runs
    When the user stops the conversation while the model runs the Python script:
      """
      while True:
          pass
      """
    Then the journal records the Python call with the outcome "cancelled"

  Scenario: the files a script writes are discarded, and the model is told in one line
    When the model runs the Python script:
      """
      with open("/tmp/draft.txt", "w") as f:
          f.write("the draft figures")
      print("written")
      """
    Then the Python call succeeds
    And the model receives "written" from Python
    And the model is told in one line that the files of the script were discarded
    And the model does not receive "the draft figures" from Python
