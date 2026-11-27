# outlookGet: one event: a single event or a series by its EntryID, or one
# occurrence of a series by its original start.
# in:  {"account": "<StoreID>", "calendar": "<EntryID>", "uid": "<EntryID>",
#       "occurrence": "<iso>" or ""}
# out: {"event": <event>}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $appt = Target $ns $store $req
  $occurrence = $null
  if ((Text (Arg $req 'occurrence')) -ne '') {
    $occurrence = Local (Arg $req 'occurrence')
  }
  @{ event = (Item $appt (Text (Arg $req 'calendar')) $occurrence) }
}
