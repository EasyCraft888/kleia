# outlookPeople: the contacts of one group, or of the default Contacts
# folder and of every group, at most "max" of them; "capped" tells the
# folders hold more. Distribution lists are left out.
# in:  {"account": "<StoreID>", "group": "<EntryID>" or "", "max": 5000}
# out: {"people": [<person>], "capped": false}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $max = 5000
  $m = Arg $req 'max'
  if (($m -is [int] -or $m -is [long]) -and $m -gt 0) {
    $max = [int] $m
  }
  $folders = New-Object System.Collections.ArrayList
  $group = Text (Arg $req 'group')
  if ($group -ne '') {
    [void] $folders.Add(@{ folder = (GroupOf $store $group); id = (Text $group) })
  } else {
    [void] $folders.Add(@{ folder = $store.GetDefaultFolder($OL_FOLDER_CONTACTS); id = '' })
    foreach ($f in (Groups $store)) {
      [void] $folders.Add(@{ folder = $f; id = (Text $f.EntryID) })
    }
  }
  $list = New-Object System.Collections.ArrayList
  $capped = $false
  foreach ($entry in $folders) {
    $items = $entry.folder.Items
    $c = $items.GetFirst()
    while ($null -ne $c) {
      if ($c.Class -eq $OL_CONTACT) {
        if ($list.Count -ge $max) {
          $capped = $true
          break
        }
        [void] $list.Add((Person $c $entry.id))
      }
      $c = $items.GetNext()
    }
    if ($capped) {
      break
    }
  }
  @{ people = $list; capped = $capped }
}
