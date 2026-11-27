# outlookDelete: deletes a single event, a whole series, or one occurrence
# of a series, unless it changed since its version was read.
# in:  {"account": "<StoreID>", "calendar": "<EntryID>", "uid": "<EntryID>",
#       "occurrence": "<iso>" or "", "version": "<iso>"}
# out: {}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $appt = Target $ns $store $req
  CheckVersion $appt (Arg $req 'version')
  $appt.Delete()
  @{}
}
