// Package policy résout le niveau de validation d'un outil à partir des règles
// de l'utilisateur.
//
// Une règle vise un outil (files.delete) ou un motif (files.*, *). La règle la
// plus spécifique l'emporte : nom exact, puis motif au préfixe le plus long. Un
// outil sans règle est « à confirmer ». Les règles ne viennent que de la
// configuration de l'utilisateur : ni un module ni un plugin ne peut fixer de
// niveau.
package policy
