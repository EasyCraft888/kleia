# outlookAccounts: the accounts of Outlook's profile that deliver to a
# store, with their address.
# in:  {}
# out: {"accounts": [{"id": "<StoreID of the delivery store>", "name": "...",
#       "addresses": ["<SMTP address>"]}]}

Main {
  param($outlook, $ns, $req)
  $list = New-Object System.Collections.ArrayList
  foreach ($account in $ns.Accounts) {
    $store = $null
    try {
      $store = $account.DeliveryStore
    } catch {
      Rethrow $_
    }
    if ($null -eq $store) {
      continue
    }
    $addresses = New-Object System.Collections.ArrayList
    $address = Text $account.SmtpAddress
    if ($address -ne '') {
      [void] $addresses.Add($address)
    }
    [void] $list.Add(@{ id = Text $store.StoreID; name = Text $account.DisplayName; addresses = $addresses })
  }
  @{ accounts = $list }
}
