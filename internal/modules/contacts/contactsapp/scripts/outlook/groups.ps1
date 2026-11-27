# outlookGroups: the contact folders under the default Contacts folder of
# the account's store.
# in:  {"account": "<StoreID>"}
# out: {"groups": [{"id": "<EntryID>", "name": "..."}]}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $list = New-Object System.Collections.ArrayList
  foreach ($f in (Groups $store)) {
    [void] $list.Add(@{ id = Text $f.EntryID; name = Text $f.Name })
  }
  @{ groups = $list }
}
