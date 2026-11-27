# outlookEvents: the occurrences of a window, on some calendar folders of
# the account (all when the list is empty), expanded by Outlook
# (IncludeRecurrences): those that end after "from" and start before "to",
# at most MAX_ITEMS per folder.
# in:  {"account": "<StoreID>", "calendars": ["<EntryID>"], "from": "<iso>",
#       "to": "<iso>"}
# out: {"events": [<event>]}, an event as Item prints it

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $from = Local (Arg $req 'from')
  $to = Local (Arg $req 'to')
  $folders = New-Object System.Collections.ArrayList
  $want = @(Arg $req 'calendars')
  if ($want.Count -eq 0 -or ($want.Count -eq 1 -and $null -eq $want[0])) {
    $folders = Calendars $store
  } else {
    foreach ($id in $want) {
      [void] $folders.Add((FolderOf $store $id))
    }
  }
  # Restrict reads a date in the user's own format, to the minute: the
  # window is widened to whole minutes, and Kleia filters it again.
  $filter = "[Start] < '" + $to.AddMinutes(1).ToString('g') + "' AND [End] > '" + $from.AddMinutes(-1).ToString('g') + "'"
  $list = New-Object System.Collections.ArrayList
  foreach ($folder in $folders) {
    $items = $folder.Items
    $items.Sort('[Start]')
    $items.IncludeRecurrences = $true
    $found = $items.Restrict($filter)
    $n = 0
    $appt = $found.GetFirst()
    while ($null -ne $appt -and $n -lt $MAX_ITEMS) {
      $n++
      if ($appt.Class -eq $OL_APPOINTMENT) {
        [void] $list.Add((Item $appt (Text $folder.EntryID) $null))
      }
      $appt = $found.GetNext()
    }
  }
  @{ events = $list }
}
