# Prelude of every classic Outlook script (PowerShell over COM, ADR 0029).
# A script is this prelude followed by its own body, both embedded in Kleia;
# nothing else is ever written into a script. Its only input is its
# standard input: one JSON document, UTF-8, parsed as data. It prints one
# JSON document, UTF-8: {"ok": true, "data": ...} or {"error": "<code>"}.
# No script sets UnRead, moves, saves or deletes a message, nor saves an
# attachment. A value of a DASL filter comes from the input as data: it is
# quoted by Quote or Like, its single quotes doubled, never pasted raw. The
# scripts are ASCII: Windows PowerShell reads a file without a BOM in the
# ANSI code page.

Set-StrictMode -Version 2
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$E_ABORT = -2147467260 # 0x80004004: the user denied Kleia in Outlook's programmatic-access warning
# class not registered, server execution failed, RPC server unavailable,
# object disconnected, RPC call failed
$UNAVAILABLE = @(-2147221164, -2146959355, -2147023174, -2147417848, -2147023170)
# MAPI_E_NOT_FOUND, an EntryID Outlook cannot read (E_INVALIDARG)
$NOT_FOUND = @(-2147221233, -2147024809)
$OL_FOLDER_INBOX = 6
$OL_MAIL = 43
$OL_TO = 1
$OL_CC = 2
$OL_BCC = 3
$OL_DISCARD = 1
$PR_INTERNET_MESSAGE_ID = 'http://schemas.microsoft.com/mapi/proptag/0x1035001F'
$PR_TRANSPORT_MESSAGE_HEADERS = 'http://schemas.microsoft.com/mapi/proptag/0x007D001F'
$PR_SMTP_ADDRESS = 'http://schemas.microsoft.com/mapi/proptag/0x39FE001F'
$PR_ATTACH_MIME_TAG = 'http://schemas.microsoft.com/mapi/proptag/0x370E001F'

class KleiaFailure : System.Exception {
  [string] $Code
  KleiaFailure([string] $code) : base('kleia') {
    $this.Code = $code
  }
}

function Fail([string] $code) {
  throw [KleiaFailure]::new($code)
}

# CodeOf is the code of an error: a failure of the script, or the HRESULT
# of a COM error, found among the inner exceptions; never its text.
function CodeOf($err) {
  $e = $err
  if ($e -is [System.Management.Automation.ErrorRecord]) {
    $e = $e.Exception
  }
  while ($null -ne $e) {
    if ($e -is [KleiaFailure]) {
      return $e.Code
    }
    if ($e.HResult -eq $E_ABORT) {
      return 'automation_denied'
    }
    if ($UNAVAILABLE -contains $e.HResult) {
      return 'app_unavailable'
    }
    if ($NOT_FOUND -contains $e.HResult) {
      return 'not_found'
    }
    $e = $e.InnerException
  }
  return 'failed'
}

# Rethrow throws again an error that is the app's answer as a whole (the
# access denied, Outlook gone); any other is left to the caller.
function Rethrow($err) {
  $code = CodeOf $err
  if ($code -eq 'automation_denied' -or $code -eq 'app_unavailable') {
    Fail $code
  }
}

function Emit($value) {
  $text = ConvertTo-Json -InputObject $value -Depth 8 -Compress
  $bytes = (New-Object System.Text.UTF8Encoding $false).GetBytes($text)
  $out = [Console]::OpenStandardOutput()
  $out.Write($bytes, 0, $bytes.Length)
  $out.Flush()
}

# Main reads the input, reaches Outlook and runs the body with Outlook, its
# MAPI namespace and the input; what the body returns is the data printed.
function Main([scriptblock] $body) {
  try {
    $buffer = New-Object System.IO.MemoryStream
    [Console]::OpenStandardInput().CopyTo($buffer)
    $req = ConvertFrom-Json -InputObject ((New-Object System.Text.UTF8Encoding $false).GetString($buffer.ToArray()))
  } catch {
    Emit @{ error = 'invalid_argument' }
    return
  }
  if ($req -isnot [System.Management.Automation.PSCustomObject]) {
    Emit @{ error = 'invalid_argument' }
    return
  }
  try {
    $outlook = New-Object -ComObject Outlook.Application
    $ns = $outlook.GetNamespace('MAPI')
  } catch {
    $code = CodeOf $_
    if ($code -ne 'automation_denied') {
      $code = 'app_unavailable'
    }
    Emit @{ error = $code }
    return
  }
  try {
    $data = & $body $outlook $ns $req
    Emit @{ ok = $true; data = $data }
  } catch {
    Emit @{ error = (CodeOf $_) }
  }
}

# Arg is the field of the input, $null when absent.
function Arg($req, [string] $name) {
  if ($null -ne $req.PSObject.Properties[$name]) {
    return $req.$name
  }
  return $null
}

function Text($v) {
  if ($v -is [string]) {
    return $v
  }
  return ''
}

# Count is a whole number of the input in 1..max.
function Count($v, [int] $max) {
  if (($v -is [int] -or $v -is [long]) -and $v -ge 1 -and $v -le $max) {
    return [int] $v
  }
  Fail 'invalid_argument'
}

# Strings are the non-empty strings of a list of the input.
function Strings($v) {
  $list = New-Object System.Collections.ArrayList
  foreach ($s in @($v)) {
    if ($s -is [string] -and $s -ne '') {
      [void] $list.Add($s)
    }
  }
  return , $list
}

# Hex tells whether v is an EntryID as Outlook writes it: hexadecimal
# digits. StoreHex, a StoreID, far longer: that of a data file holds its
# path, that of an Exchange mailbox its DN.
function Hex($v) {
  return ($v -is [string]) -and ($v -match '^[0-9A-Fa-f]{1,512}$')
}

function StoreHex($v) {
  return ($v -is [string]) -and ($v.Length -le 4096) -and ($v -match '^[0-9A-Fa-f]+$')
}

# Quote is a DASL string literal of v: v in single quotes, its own single
# quotes doubled. Like is a literal that matches v anywhere.
function Quote([string] $v) {
  return "'" + $v.Replace("'", "''") + "'"
}

function Like([string] $v) {
  return "'%" + $v.Replace("'", "''") + "%'"
}

# When is a DASL date literal: UTC, in the general format Outlook reads.
function When([datetime] $d) {
  return Quote ($d.ToUniversalTime().ToString('g'))
}

# StoreOf is the store of the StoreID Kleia stored, never found by name.
function StoreOf($ns, $id) {
  if (-not (StoreHex $id)) {
    Fail 'invalid_argument'
  }
  foreach ($store in $ns.Stores) {
    if ($store.StoreID -ieq $id) {
      return $store
    }
  }
  Fail 'account_missing'
}

# AccountOf is the Outlook account whose delivery store has that StoreID.
function AccountOf($ns, $id) {
  if (-not (StoreHex $id)) {
    Fail 'invalid_argument'
  }
  foreach ($account in $ns.Accounts) {
    $store = $null
    try {
      $store = $account.DeliveryStore
    } catch {
      Rethrow $_
    }
    if ($null -ne $store -and $store.StoreID -ieq $id) {
      return $account
    }
  }
  Fail 'account_missing'
}

# FolderOf is the store's folder of that name, the inbox when empty or
# "inbox", compared without case.
function FolderOf($store, $name) {
  $want = Text $name
  if ($want -eq '' -or $want -ieq 'inbox') {
    return $store.GetDefaultFolder($OL_FOLDER_INBOX)
  }
  foreach ($folder in $store.GetRootFolder().Folders) {
    if ($folder.Name -ieq $want) {
      return $folder
    }
  }
  Fail 'mailbox_missing'
}

# Newest sorts the items newest first, in place.
function Newest($items) {
  $items.Sort('[ReceivedTime]', $true)
}

# WindowStart is the ReceivedTime of the oldest of the n most recent items,
# $null when there are no more than n.
function WindowStart($items, [int] $n) {
  if ($items.Count -le $n) {
    return $null
  }
  Newest $items
  $seen = 0
  $last = $null
  $item = $items.GetFirst()
  while ($null -ne $item -and $seen -lt $n) {
    $seen++
    try {
      $last = $item.ReceivedTime
    } catch {
      Rethrow $_
    }
    $item = $items.GetNext()
  }
  return $last
}

function Iso($d) {
  if ($d -is [datetime] -and $d.Year -lt 4501) {
    return $d.ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss'Z'", [System.Globalization.CultureInfo]::InvariantCulture)
  }
  return ''
}

# Prop is a MAPI property of an item read through its PropertyAccessor,
# '' when the item has none.
function Prop($item, [string] $tag) {
  try {
    return Text ($item.PropertyAccessor.GetProperty($tag))
  } catch {
    Rethrow $_
    return ''
  }
}

# Named is "name" <address>, the name quoted, or what there is of both.
function Named([string] $name, [string] $address) {
  if ($address -eq '') {
    return $name
  }
  if ($name -eq '' -or $name -ieq $address) {
    return $address
  }
  return '"' + $name.Replace('\', '\\').Replace('"', '\"') + '" <' + $address + '>'
}

# SenderOf is the sender of a message, its SMTP address even for an
# Exchange sender.
function SenderOf($item) {
  $address = ''
  try {
    if ($item.SenderEmailType -eq 'EX') {
      $user = $item.Sender.GetExchangeUser()
      if ($null -ne $user) {
        $address = Text $user.PrimarySmtpAddress
      }
    } else {
      $address = Text $item.SenderEmailAddress
    }
  } catch {
    Rethrow $_
  }
  return Named (Text $item.SenderName) $address
}

# AddressOf is the SMTP address of a recipient.
function AddressOf($recipient) {
  $address = Prop $recipient $PR_SMTP_ADDRESS
  if ($address -eq '') {
    $address = Text $recipient.Address
  }
  return $address
}

# Summary is a message as the list and search scripts report it.
function Summary($item, [string] $mailbox) {
  return @{
    id          = Text $item.EntryID
    mailbox     = $mailbox
    from        = SenderOf $item
    subject     = Text $item.Subject
    date        = Iso $item.ReceivedTime
    read        = -not $item.UnRead
    attachments = $item.Attachments.Count -gt 0
  }
}

# Summaries are the mail items among items, in their order, at most n.
function Summaries($items, [int] $n, [string] $mailbox) {
  $list = New-Object System.Collections.ArrayList
  $item = $items.GetFirst()
  while ($null -ne $item -and $list.Count -lt $n) {
    if ($item.Class -eq $OL_MAIL) {
      [void] $list.Add((Summary $item $mailbox))
    }
    $item = $items.GetNext()
  }
  return , $list
}

# ItemOf is the mail item of an EntryID in the store.
function ItemOf($ns, $store, $id) {
  if (-not (Hex $id)) {
    Fail 'invalid_argument'
  }
  $item = $ns.GetItemFromID($id, $store.StoreID)
  if ($null -eq $item -or $item.Class -ne $OL_MAIL) {
    Fail 'not_found'
  }
  return $item
}
