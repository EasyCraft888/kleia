# outlookGet: one contact of the account's address book by its EntryID:
# in the store's default Contacts folder or in one of its groups (its
# direct contact subfolders), its group then that folder. A contact
# anywhere else in the store (Deleted Items, a deeper folder) is not found.
# in:  {"account": "<StoreID>", "id": "<EntryID>"}
# out: {"person": <person>}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $id = Arg $req 'id'
  if (-not (Hex $id)) {
    Fail 'not_found'
  }
  $c = $ns.GetItemFromID($id, $store.StoreID)
  if ($null -eq $c -or $c.Class -ne $OL_CONTACT) {
    Fail 'not_found'
  }
  $group = ''
  $parent = Text $c.Parent.EntryID
  $book = $store.GetDefaultFolder($OL_FOLDER_CONTACTS)
  $inBook = ($parent -ne '') -and ((Text $book.EntryID) -ieq $parent)
  foreach ($f in (Groups $store)) {
    if ($f.EntryID -ieq $parent) {
      $group = Text $f.EntryID
      $inBook = $true
    }
  }
  if (-not $inBook) {
    Fail 'not_found'
  }
  @{ person = (Person $c $group) }
}
