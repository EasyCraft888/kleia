# outlookSearch: among the "window" most recent messages of a folder, those
# matching every criterion given, newest first, at most "limit".
# in:  {"account": "<StoreID>", "mailbox": "" | "<name>", "window": n,
#       "limit": n, "text": "", "from": "", "since": "" | "<RFC 3339>",
#       "before": "" | "<RFC 3339>", "unread": bool}
# out: {"messages": [summary, as outlookList], "total": <items in the folder>}
# Items.Restrict with a DASL filter: the window as a ReceivedTime bound, the
# text in the subject or the body, the sender in its name or address, each
# value a quoted literal (Like, When), never filter text.

Main {
  param($outlook, $ns, $req)
  $limit = Count (Arg $req 'limit') 100
  $size = Count (Arg $req 'window') 500
  $folder = FolderOf (StoreOf $ns (Arg $req 'account')) (Arg $req 'mailbox')
  $items = $folder.Items
  $total = $items.Count
  $filters = New-Object System.Collections.ArrayList
  $start = WindowStart $items $size
  if ($null -ne $start) {
    [void] $filters.Add('"urn:schemas:httpmail:datereceived" >= ' + (When $start))
  }
  foreach ($bound in @(@('since', '>='), @('before', '<'))) {
    $v = Text (Arg $req $bound[0])
    if ($v -ne '') {
      $d = [datetime]::MinValue
      if (-not [datetime]::TryParse($v, [System.Globalization.CultureInfo]::InvariantCulture, [System.Globalization.DateTimeStyles]::AdjustToUniversal, [ref] $d)) {
        Fail 'invalid_argument'
      }
      [void] $filters.Add('"urn:schemas:httpmail:datereceived" ' + $bound[1] + ' ' + (When $d))
    }
  }
  $text = Text (Arg $req 'text')
  if ($text -ne '') {
    [void] $filters.Add('("urn:schemas:httpmail:subject" LIKE ' + (Like $text) + ' OR "urn:schemas:httpmail:textdescription" LIKE ' + (Like $text) + ')')
  }
  $from = Text (Arg $req 'from')
  if ($from -ne '') {
    [void] $filters.Add('("urn:schemas:httpmail:fromname" LIKE ' + (Like $from) + ' OR "urn:schemas:httpmail:fromemail" LIKE ' + (Like $from) + ')')
  }
  if ((Arg $req 'unread') -eq $true) {
    [void] $filters.Add('"urn:schemas:httpmail:read" = 0')
  }
  if ($filters.Count -gt 0) {
    $items = $items.Restrict('@SQL=' + ($filters -join ' AND '))
  }
  Newest $items
  @{ messages = (Summaries $items $limit $folder.Name); total = $total }
}
