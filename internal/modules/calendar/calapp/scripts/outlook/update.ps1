# outlookUpdate: changes the fields set of a single event, of a series, or
# of one occurrence (Outlook keeps it as an exception of its series),
# unless it changed since its version was read.
# in:  {"account": "<StoreID>", "calendar": "<EntryID>", "uid": "<EntryID>",
#       "occurrence": "<iso>" or "", "version": "<iso>", "set": {...}}
# out: {}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $appt = Target $ns $store $req
  CheckVersion $appt (Arg $req 'version')
  Apply $appt (Arg $req 'set')
  $appt.Save()
  @{}
}
