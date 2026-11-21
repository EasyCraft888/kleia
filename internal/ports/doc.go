// Package ports déclare les ports du domaine : LLM, Approver,
// ConversationStore, Journal, Secrets, Config et Notifier, ainsi que leurs
// types. Il ne dépend d'aucune implémentation.
//
// Les outils n'ont pas de port : côté domaine, ce sont des Command construites
// par le cœur (package command), pour qu'aucun chemin ne contourne la sécurité.
package ports
