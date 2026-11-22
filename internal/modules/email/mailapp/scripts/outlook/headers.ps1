# outlookHeaders: what a reply needs of one message, no body: its
# Message-ID and its transport headers, read through its PropertyAccessor.
# in:  {"account": "<StoreID>", "mailbox": "", "id": "<EntryID>"}
# out: {"from": "...", "subject": "...", "date": "<RFC 3339>",
#       "messageId": "<...>", "headers": "<the headers, as received>"}

Main {
  param($outlook, $ns, $req)
  $item = ItemOf $ns (StoreOf $ns (Arg $req 'account')) (Arg $req 'id')
  @{
    from      = SenderOf $item
    subject   = Text $item.Subject
    date      = Iso $item.ReceivedTime
    messageId = Prop $item $PR_INTERNET_MESSAGE_ID
    headers   = Prop $item $PR_TRANSPORT_MESSAGE_HEADERS
  }
}
