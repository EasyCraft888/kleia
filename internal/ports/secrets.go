package ports

import "context"

// Secrets est le port du coffre-fort. Les secrets se lisent par référence :
// la configuration ne contient jamais de clé en clair.
type Secrets interface {
	Get(ctx context.Context, ref SecretRef) (string, error)
}

// SecretRef référence un secret du coffre-fort (ex. « provider/anthropic »).
type SecretRef string
