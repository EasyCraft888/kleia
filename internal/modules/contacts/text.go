package contacts

// PlainText is external text made safe to show on one line, as ADR 0026
// says (the rule the approval details follow): what the contacts panel
// shows of a contact's fields and of a group's name.
func PlainText(s string) string { return detailText(s) }
