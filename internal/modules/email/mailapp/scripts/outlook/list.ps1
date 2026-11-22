# outlookList: the newest messages of a folder of the account's store.
# in:  {"account": "<StoreID>", "mailbox": "" | "<name>", "limit": n}
# out: {"messages": [{"id": "<EntryID>", "mailbox": "...", "from": "...",
#       "subject": "...", "date": "<RFC 3339>", "read": bool,
#       "attachments": bool}]}

Main {
  param($outlook, $ns, $req)
  $limit = Count (Arg $req 'limit') 100
  $folder = FolderOf (StoreOf $ns (Arg $req 'account')) (Arg $req 'mailbox')
  $items = $folder.Items
  Newest $items
  @{ messages = (Summaries $items $limit $folder.Name) }
}
