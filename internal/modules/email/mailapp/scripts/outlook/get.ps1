# outlookGet: one message of the account's store, by its EntryID: its
# text and HTML as Outlook gives them, its attachments described from their
# metadata, never saved.
# in:  {"account": "<StoreID>", "mailbox": "", "id": "<EntryID>", "maxSource": n}
# out: {"id": "...", "from": "...", "to": [{"name": "", "address": ""}],
#       "cc": [...], "subject": "...", "date": "<RFC 3339>", "read": bool,
#       "text": "...", "html": "...", "source": "", "sourceTruncated": false,
#       "attachments": [{"name": "", "type": "", "size": n}]}

Main {
  param($outlook, $ns, $req)
  $item = ItemOf $ns (StoreOf $ns (Arg $req 'account')) (Arg $req 'id')
  $to = New-Object System.Collections.ArrayList
  $cc = New-Object System.Collections.ArrayList
  foreach ($r in $item.Recipients) {
    $entry = @{ name = Text $r.Name; address = AddressOf $r }
    if ($r.Type -eq $OL_TO) {
      [void] $to.Add($entry)
    } elseif ($r.Type -eq $OL_CC) {
      [void] $cc.Add($entry)
    }
  }
  $attachments = New-Object System.Collections.ArrayList
  foreach ($a in $item.Attachments) {
    [void] $attachments.Add(@{ name = Text $a.FileName; type = Prop $a $PR_ATTACH_MIME_TAG; size = [long] $a.Size })
  }
  @{
    id              = Text $item.EntryID
    from            = SenderOf $item
    to              = $to
    cc              = $cc
    subject         = Text $item.Subject
    date            = Iso $item.ReceivedTime
    read            = -not $item.UnRead
    text            = Text $item.Body
    html            = Text $item.HTMLBody
    source          = ''
    sourceTruncated = $false
    attachments     = $attachments
  }
}
