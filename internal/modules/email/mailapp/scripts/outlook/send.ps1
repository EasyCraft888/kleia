# outlookSend: sends one plain-text message from an account, once. A reply
# (replyTo, a Message-ID) goes through Outlook's own MailItem.Reply() to the
# original, found by a DASL lookup on PR_INTERNET_MESSAGE_ID among the
# "window" most recent messages of the account's inbox; its text and
# recipients are replaced. Each file of "attachments" (absolute paths of
# the copies Kleia staged for this send, ADR 0085) is attached before
# Send(): a path that is not an absolute path of an existing regular file,
# or a message that does not then hold every file, discards the message and
# fails with invalid_argument. Attachments.Add
# copies the file into the message: Kleia deletes its copies once the
# script returned.
# in:  {"account": "<StoreID>", "from": "<address>", "to": ["..."], "cc": [...],
#       "bcc": [...], "subject": "...", "text": "...", "replyTo": "" | "<id>",
#       "window": n, "attachments": ["C:\absolute\path", ...] (optional)}
# out: {}
# Once Send() is called, any failure but the access denied leaves the
# outcome unknown.

# Original is the message of that Message-ID among the n most recent of the
# store's inbox.
function Original($store, [string] $id, [int] $n) {
  if ($id -notmatch '^<[^<>\s]{1,995}>$') {
    Fail 'invalid_argument'
  }
  $items = $store.GetDefaultFolder($OL_FOLDER_INBOX).Items
  $filter = '"' + $PR_INTERNET_MESSAGE_ID + '" = ' + (Quote $id)
  $start = WindowStart $items $n
  if ($null -ne $start) {
    $filter = $filter + ' AND "urn:schemas:httpmail:datereceived" >= ' + (When $start)
  }
  $found = $items.Restrict('@SQL=' + $filter)
  $item = $found.GetFirst()
  while ($null -ne $item) {
    if ($item.Class -eq $OL_MAIL) {
      return $item
    }
    $item = $found.GetNext()
  }
  Fail 'not_found'
}

# Address replaces the recipients of the message by those given.
function Address($mail, $req) {
  while ($mail.Recipients.Count -gt 0) {
    $mail.Recipients.Remove(1)
  }
  foreach ($kind in @(@('to', $OL_TO), @('cc', $OL_CC), @('bcc', $OL_BCC))) {
    foreach ($a in (Strings (Arg $req $kind[0]))) {
      $r = $mail.Recipients.Add($a)
      $r.Type = $kind[1]
    }
  }
  if (-not $mail.Recipients.ResolveAll()) {
    Fail 'invalid_argument'
  }
}

# Attach adds each file of the input's attachments to the message: only
# absolute paths (a drive or a UNC share) of existing regular files.
function Attach($mail, $req) {
  $paths = Arg $req 'attachments'
  if ($null -eq $paths) {
    return
  }
  foreach ($p in @($paths)) {
    if (-not ($p -is [string]) -or -not ($p -match '^([A-Za-z]:\\|\\\\[^\\])') -or -not (RegularFile $p)) {
      Fail 'invalid_argument'
    }
    [void] $mail.Attachments.Add($p)
  }
  if ($mail.Attachments.Count -ne @($paths).Count) {
    Fail 'invalid_argument'
  }
}

# RegularFile tells whether p is an existing file, neither a folder, a
# link (a reparse point) nor a device.
function RegularFile([string] $p) {
  try {
    if (-not [System.IO.File]::Exists($p)) {
      return $false
    }
    $special = [System.IO.FileAttributes]::Directory -bor [System.IO.FileAttributes]::ReparsePoint -bor [System.IO.FileAttributes]::Device
    return -not ([System.IO.File]::GetAttributes($p) -band $special)
  } catch {
    return $false
  }
}

# Discard closes a message not sent without saving it, best effort.
function Discard($mail) {
  try {
    $mail.Close($OL_DISCARD)
  } catch {
    # nothing was sent; Outlook may keep the draft open
  }
}

Main {
  param($outlook, $ns, $req)
  $account = AccountOf $ns (Arg $req 'account')
  if (-not ((Text $account.SmtpAddress) -ieq (Text (Arg $req 'from')))) {
    Fail 'invalid_argument'
  }
  $replyTo = Text (Arg $req 'replyTo')
  if ($replyTo -eq '') {
    $mail = $outlook.CreateItem(0)
  } else {
    $mail = (Original $account.DeliveryStore $replyTo (Count (Arg $req 'window') 500)).Reply()
  }
  try {
    Address $mail $req
    $mail.Subject = Text (Arg $req 'subject')
    $mail.Body = Text (Arg $req 'text')
    Attach $mail $req
    [void] [System.__ComObject].InvokeMember('SendUsingAccount', [System.Reflection.BindingFlags]::SetProperty, $null, $mail, @($account))
  } catch {
    Discard $mail
    throw
  }
  try {
    $mail.Send()
  } catch {
    if ((CodeOf $_) -eq 'automation_denied') {
      Fail 'automation_denied'
    }
    Fail 'outcome_unknown'
  }
  @{}
}
