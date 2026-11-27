# Prelude of every classic Outlook contacts script (PowerShell over COM,
# ADR 0029, ADR 0081). A script is this prelude followed by its own body,
# both embedded in Kleia; nothing else is ever written into a script. Its
# only input is its standard input: one JSON document, UTF-8, parsed as
# data. It prints one JSON document, UTF-8: {"ok": true, "data": ...} or
# {"error": "<code>"}. The scripts only read: none sets a property, none
# saves. The scripts are ASCII: Windows PowerShell reads a file without a
# BOM in the ANSI code page. A person is printed as the Contacts scripts
# print it (scripts/apple/common.js), its labels "home", "work", "mobile"
# or "other", its groups the contact folder under the default one that
# holds it (none for the default folder).

Set-StrictMode -Version 2
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$E_ABORT = -2147467260 # 0x80004004: the user denied Kleia in Outlook's programmatic-access warning
# class not registered, server execution failed, RPC server unavailable,
# object disconnected, RPC call failed
$UNAVAILABLE = @(-2147221164, -2146959355, -2147023174, -2147417848, -2147023170)
# MAPI_E_NOT_FOUND, an EntryID Outlook cannot read (E_INVALIDARG)
$NOT_FOUND = @(-2147221233, -2147024809)
$OL_FOLDER_CONTACTS = 10
$OL_CONTACT = 40
$OL_CONTACT_ITEM = 2
$NO_DATE = 4501 # the year of Outlook's "None"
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
  if ($d -is [datetime] -and $d.Year -lt $NO_DATE) {
    return $d.ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss'Z'", $INVARIANT)
  }
  return ''
}

function Birthday($d) {
  if ($d -is [datetime] -and $d.Year -lt $NO_DATE) {
    return $d.ToString('yyyy-MM-dd', $INVARIANT)
  }
  return ''
}

# Groups are the contact folders under the store's default Contacts
# folder.
function Groups($store) {
  $list = New-Object System.Collections.ArrayList
  foreach ($f in $store.GetDefaultFolder($OL_FOLDER_CONTACTS).Folders) {
    if ($f.DefaultItemType -eq $OL_CONTACT_ITEM) {
      [void] $list.Add($f)
    }
  }
  return , $list
}

# GroupOf is the group of an EntryID.
function GroupOf($store, $id) {
  if (-not (Hex $id)) {
    Fail 'group_missing'
  }
  foreach ($f in (Groups $store)) {
    if ($f.EntryID -ieq $id) {
      return $f
    }
  }
  Fail 'group_missing'
}

function AddValue($list, $value, [string] $label) {
  $v = Text $value
  if ($v -ne '') {
    [void] $list.Add(@{ value = $v; label = $label })
  }
}

function AddAddress($list, $street, $city, $region, $postalCode, $country, [string] $label) {
  $a = @{
    street     = (Text $street)
    city       = (Text $city)
    region     = (Text $region)
    postalCode = (Text $postalCode)
    country    = (Text $country)
    label      = $label
  }
  if (($a.street + $a.city + $a.region + $a.postalCode + $a.country) -ne '') {
    [void] $list.Add($a)
  }
}

# Person is a ContactItem as the scripts print it; group is the EntryID of
# its group, '' for the default folder.
function Person($c, [string] $group) {
  $emails = New-Object System.Collections.ArrayList
  AddValue $emails $c.Email1Address 'other'
  AddValue $emails $c.Email2Address 'other'
  AddValue $emails $c.Email3Address 'other'
  $phones = New-Object System.Collections.ArrayList
  AddValue $phones $c.MobileTelephoneNumber 'mobile'
  AddValue $phones $c.HomeTelephoneNumber 'home'
  AddValue $phones $c.Home2TelephoneNumber 'home'
  AddValue $phones $c.BusinessTelephoneNumber 'work'
  AddValue $phones $c.Business2TelephoneNumber 'work'
  AddValue $phones $c.OtherTelephoneNumber 'other'
  $addresses = New-Object System.Collections.ArrayList
  AddAddress $addresses $c.HomeAddressStreet $c.HomeAddressCity $c.HomeAddressState $c.HomeAddressPostalCode $c.HomeAddressCountry 'home'
  AddAddress $addresses $c.BusinessAddressStreet $c.BusinessAddressCity $c.BusinessAddressState $c.BusinessAddressPostalCode $c.BusinessAddressCountry 'work'
  AddAddress $addresses $c.OtherAddressStreet $c.OtherAddressCity $c.OtherAddressState $c.OtherAddressPostalCode $c.OtherAddressCountry 'other'
  $urls = New-Object System.Collections.ArrayList
  foreach ($u in @($c.WebPage, $c.BusinessHomePage, $c.PersonalHomePage)) {
    $v = Text $u
    if ($v -ne '' -and -not $urls.Contains($v)) {
      [void] $urls.Add($v)
    }
  }
  $groups = New-Object System.Collections.ArrayList
  if ($group -ne '') {
    [void] $groups.Add($group)
  }
  return @{
    id           = Text $c.EntryID
    version      = Iso $c.LastModificationTime
    displayName  = Text $c.FullName
    givenName    = Text $c.FirstName
    familyName   = Text $c.LastName
    nickname     = Text $c.NickName
    organization = Text $c.CompanyName
    jobTitle     = Text $c.JobTitle
    emails       = $emails
    phones       = $phones
    addresses    = $addresses
    birthday     = Birthday $c.Birthday
    urls         = $urls
    notes        = Text $c.Body
    groups       = $groups
  }
}
