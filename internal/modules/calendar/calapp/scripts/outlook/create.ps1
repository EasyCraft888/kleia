# outlookCreate: a new single appointment in a calendar folder of the
# account, saved, not sent: it invites no one.
# in:  {"account": "<StoreID>", "calendar": "<EntryID>", "set": {"title": "...",
#       "location": "...", "description": "...", "start": "...", "end": "...",
#       "allDay": false}}
# out: {"uid": "<EntryID>"}

Main {
  param($ns, $req)
  $store = StoreOf $ns (Arg $req 'account')
  $folder = FolderOf $store (Arg $req 'calendar')
  $set = Arg $req 'set'
  if ($null -eq (Arg $set 'start')) {
    Fail 'invalid_argument'
  }
  $appt = $folder.Items.Add($OL_APPOINTMENT_ITEM)
  Apply $appt $set
  $appt.Save()
  @{ uid = Text $appt.EntryID }
}
