# outlookCalendars: the calendar folders of the account's store, its
# default calendar first.
# in:  {"account": "<StoreID>"}
# out: {"calendars": [{"id": "<EntryID>", "name": "...", "writable": true,
#       "default": true}]}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $list = New-Object System.Collections.ArrayList
  $first = $true
  foreach ($f in (Calendars $store)) {
    [void] $list.Add(@{ id = Text $f.EntryID; name = Text $f.Name; writable = $true; default = $first })
    $first = $false
  }
  @{ calendars = $list }
}
