// Package files is the files module: the tools files.search, files.read,
// files.create, files.move and files.delete, limited to the folders the user
// allowed.
//
// Every path goes through fsguard, built on each call from the current
// settings (allowed folders) and the protected zones of the application: a
// change of the allowed folders applies at once. A downloaded file (system
// marker or Downloads folder) is external content: its result raises the
// untrusted mark (command.Output.External, ADR 0011).
package files
