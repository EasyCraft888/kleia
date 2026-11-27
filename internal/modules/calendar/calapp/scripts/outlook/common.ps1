# Prelude of every classic Outlook calendar script (PowerShell over COM,
# ADR 0029, ADR 0080). A script is this prelude followed by its own body,
# both embedded in Kleia; nothing else is ever written into a script. Its
# only input is its standard input: one JSON document, UTF-8, parsed as
# data. It prints one JSON document, UTF-8: {"ok": true, "data": ...} or
# {"error": "<code>"}. Instants are ISO 8601 in UTC; the dates of an
# all-day event "yyyy-MM-dd", its end exclusive. A value of a Restrict
# filter is a date Kleia formats, never text of the input. The scripts are
# ASCII: Windows PowerShell reads a file without a BOM in the ANSI code
# page.

Set-StrictMode -Version 2
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$E_ABORT = -2147467260 # 0x80004004: the user denied Kleia in Outlook's programmatic-access warning
# class not registered, server execution failed, RPC server unavailable,
# object disconnected, RPC call failed
$UNAVAILABLE = @(-2147221164, -2146959355, -2147023174, -2147417848, -2147023170)
# MAPI_E_NOT_FOUND, an EntryID Outlook cannot read (E_INVALIDARG)
$NOT_FOUND = @(-2147221233, -2147024809)
# E_ACCESSDENIED, MAPI_E_NO_ACCESS
$READ_ONLY = @(-2147024891, -2147221238)
$OL_FOLDER_CALENDAR = 9
$OL_APPOINTMENT = 26
$OL_APPOINTMENT_ITEM = 1
$MAX_ITEMS = 5000
$PR_SMTP_ADDRESS = 'http://schemas.microsoft.com/mapi/proptag/0x39FE001F'
$INVARIANT = [System.Globalization.CultureInfo]::InvariantCulture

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
    if ($READ_ONLY -contains $e.HResult) {
      return 'read_only'
    }
    $e = $e.InnerException
  }
  return 'failed'
}

function Emit($value) {
  $text = ConvertTo-Json -InputObject $value -Depth 8 -Compress
  $bytes = (New-Object System.Text.UTF8Encoding $false).GetBytes($text)
  $out = [Console]::OpenStandardOutput()
  $out.Write($bytes, 0, $bytes.Length)
  $out.Flush()
}

# Main reads the input, reaches Outlook and runs the body with its MAPI
# namespace and the input; what the body returns is the data printed.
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
    $data = & $body $ns $req
    Emit @{ ok = $true; data = $data }
  } catch {
    Emit @{ error = (CodeOf $_) }
  }
}

# Arg is the field of the input, $null when absent.
function Arg($req, [string] $name) {
  if ($null -ne $req -and $null -ne $req.PSObject.Properties[$name]) {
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

# Hex tells whether v is an EntryID as Outlook writes it. StoreHex, a
# StoreID, far longer.
function Hex($v) {
  return ($v -is [string]) -and ($v -match '^[0-9A-Fa-f]{1,512}$')
}

function StoreHex($v) {
  return ($v -is [string]) -and ($v.Length -le 4096) -and ($v -match '^[0-9A-Fa-f]+$')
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

function Iso($d) {
  if ($d -is [datetime] -and $d.Year -lt 4501) {
    return $d.ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss'Z'", $INVARIANT)
  }
  return ''
}

# Local reads an instant of the input as Outlook's local time.
function Local($v) {
  $t = Text $v
  try {
    return [datetime]::Parse($t, $INVARIANT, [System.Globalization.DateTimeStyles]::RoundtripKind).ToLocalTime()
  } catch {
    Fail 'invalid_argument'
  }
}

# When reads a start or an end of the input: an instant, or the local
# midnight of a date of an all-day event.
function When($v, [bool] $allDay) {
  if (-not $allDay) {
    return Local $v
  }
  try {
    return [datetime]::ParseExact((Text $v), 'yyyy-MM-dd', $INVARIANT)
  } catch {
    Fail 'invalid_argument'
  }
}

# Calendars are the store's calendar folders: its default calendar and
# the calendars under it.
function Calendars($store) {
  $list = New-Object System.Collections.ArrayList
  $default = $store.GetDefaultFolder($OL_FOLDER_CALENDAR)
  [void] $list.Add($default)
  foreach ($f in $default.Folders) {
    if ($f.DefaultItemType -eq $OL_APPOINTMENT_ITEM) {
      [void] $list.Add($f)
    }
  }
  return , $list
}

# FolderOf is the store's calendar folder of an EntryID.
function FolderOf($store, $id) {
  if (-not (Hex $id)) {
    Fail 'invalid_argument'
  }
  foreach ($f in (Calendars $store)) {
    if ($f.EntryID -ieq $id) {
      return $f
    }
  }
  Fail 'calendar_missing'
}

# Availability is Kleia's name of a BusyStatus.
function Availability([int] $s) {
  switch ($s) {
    0 { return 'free' }
    1 { return 'tentative' }
    2 { return 'busy' }
    3 { return 'out_of_office' }
  }
  return 'unknown'
}

function AddressOf($recipient) {
  $address = ''
  try {
    $address = Text ($recipient.PropertyAccessor.GetProperty($PR_SMTP_ADDRESS))
  } catch {
    $address = ''
  }
  if ($address -eq '') {
    $address = Text $recipient.Address
  }
  return $address
}

# OriginalStart is the start an occurrence had in its series: that of the
# exception that moved it, else its own.
function OriginalStart($master, $item) {
  try {
    foreach ($ex in $master.GetRecurrencePattern().Exceptions) {
      if (-not $ex.Deleted -and $ex.AppointmentItem.Start -eq $item.Start) {
        return $ex.OriginalDate
      }
    }
  } catch {
    $code = CodeOf $_
    if ($code -eq 'automation_denied' -or $code -eq 'app_unavailable') {
      Fail $code
    }
  }
  return $item.Start
}

# Item is an appointment as the scripts print it. The dates of an all-day
# event are its local midnights, as instants.
function Item($appt, [string] $calendar, $occurrence) {
  $attendees = New-Object System.Collections.ArrayList
  foreach ($r in $appt.Recipients) {
    [void] $attendees.Add(@{ name = (Text $r.Name); address = (AddressOf $r) })
  }
  $uid = Text $appt.EntryID
  $occ = ''
  $recurring = [bool] $appt.IsRecurring
  if ($appt.RecurrenceState -eq 1 -or $appt.RecurrenceState -eq 3) {
    # an occurrence, or an exception: its series is its parent
    $master = $appt.Parent
    $uid = Text $master.EntryID
    if ($null -eq $occurrence) {
      $occurrence = OriginalStart $master $appt
    }
    $occ = Iso $occurrence
    $recurring = $true
  }
  return @{
    calendar     = $calendar
    uid          = $uid
    occurrence   = $occ
    start        = Iso $appt.Start
    end          = Iso $appt.End
    allDay       = [bool] $appt.AllDayEvent
    title        = Text $appt.Subject
    location     = Text $appt.Location
    description  = Text $appt.Body
    organizer    = @{ name = (Text $appt.Organizer); address = '' }
    attendees    = $attendees
    recurring    = $recurring
    version      = Iso $appt.LastModificationTime
    availability = Availability $appt.BusyStatus
  }
}

# Target is the appointment an input names: the series or single event of
# its EntryID, or one occurrence of it by its original start.
function Target($ns, $store, $req) {
  $uid = Arg $req 'uid'
  if (-not (Hex $uid)) {
    Fail 'invalid_argument'
  }
  $appt = $ns.GetItemFromID($uid, $store.StoreID)
  if ($null -eq $appt -or $appt.Class -ne $OL_APPOINTMENT) {
    Fail 'not_found'
  }
  $occurrence = Text (Arg $req 'occurrence')
  if ($occurrence -eq '') {
    return $appt
  }
  if (-not $appt.IsRecurring) {
    Fail 'not_found'
  }
  $original = Local $occurrence
  try {
    return $appt.GetRecurrencePattern().GetOccurrence($original)
  } catch {
    $code = CodeOf $_
    if ($code -ne 'failed' -and $code -ne 'not_found') {
      Fail $code
    }
  }
  # GetOccurrence finds an occurrence at its start in the series: one moved
  # by an exception is found by its original date instead.
  try {
    foreach ($ex in $appt.GetRecurrencePattern().Exceptions) {
      if (-not $ex.Deleted -and $ex.OriginalDate -eq $original) {
        return $ex.AppointmentItem
      }
    }
  } catch {
    $code = CodeOf $_
    if ($code -ne 'failed' -and $code -ne 'not_found') {
      Fail $code
    }
  }
  Fail 'not_found'
}

function CheckVersion($appt, $want) {
  $v = Text $want
  if ($v -ne '' -and (Iso $appt.LastModificationTime) -ne $v) {
    Fail 'changed'
  }
}

# Apply sets the fields of the input on an appointment.
function Apply($appt, $set) {
  $title = Arg $set 'title'
  if ($title -is [string]) {
    $appt.Subject = $title
  }
  $location = Arg $set 'location'
  if ($location -is [string]) {
    $appt.Location = $location
  }
  $description = Arg $set 'description'
  if ($description -is [string]) {
    $appt.Body = $description
  }
  if ($null -ne (Arg $set 'start')) {
    $allDay = (Arg $set 'allDay') -eq $true
    $start = When (Arg $set 'start') $allDay
    $end = When (Arg $set 'end') $allDay
    if ($end -lt $start) {
      Fail 'invalid_argument'
    }
    $appt.AllDayEvent = $allDay
    $appt.Start = $start
    $appt.End = $end
  }
}
