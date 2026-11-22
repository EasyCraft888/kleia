// Package keyring implémente le port Secrets avec le coffre-fort du système
// (Trousseau macOS, Gestionnaire d'identification Windows, Secret Service sous
// Linux), avec une variable d'environnement en secours.
//
// Les valeurs ne sont jamais écrites dans un fichier, ni reproduites dans un
// message d'erreur ou un journal : seules les références le sont.
package keyring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/ports"
)

// Service est le nom sous lequel les secrets sont rangés dans le coffre-fort.
const Service = "Kleia"

// ErrNotFound est renvoyée quand un secret n'est ni dans le coffre-fort ni
// dans l'environnement.
// It wraps ports.ErrSecretNotFound.
var ErrNotFound = fmt.Errorf("secret introuvable: %w", ports.ErrSecretNotFound)

var nonAlnum = regexp.MustCompile(`[^A-Z0-9]+`)

// Aliases associe des références à des variables d'environnement usuelles.
var Aliases = map[ports.SecretRef]string{
	"provider/anthropic":  "ANTHROPIC_API_KEY",
	"provider/openai":     "OPENAI_API_KEY",
	"provider/openrouter": "OPENROUTER_API_KEY",
}

// EnvName renvoie la variable d'environnement de secours d'une référence :
// provider/anthropic → KLEIA_SECRET_PROVIDER_ANTHROPIC.
func EnvName(ref ports.SecretRef) string {
	return "KLEIA_SECRET_" + strings.Trim(nonAlnum.ReplaceAllString(strings.ToUpper(string(ref)), "_"), "_")
}

// Store est le coffre-fort.
type Store struct {
	lookupEnv func(string) (string, bool)
}

// New crée le coffre-fort.
func New() *Store {
	return &Store{lookupEnv: os.LookupEnv}
}

func check(ref ports.SecretRef) error {
	if !ref.Valid() {
		return fmt.Errorf("keyring : référence invalide %q", ref)
	}
	return nil
}

// Get implémente ports.Secrets : coffre-fort d'abord, puis KLEIA_SECRET_…,
// puis la variable usuelle du fournisseur (ANTHROPIC_API_KEY…).
func (s *Store) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if err := check(ref); err != nil {
		return "", err
	}
	value, err := gokeyring.Get(Service, string(ref))
	if err == nil && value != "" {
		return value, nil
	}
	for _, name := range []string{EnvName(ref), Aliases[ref]} {
		if name == "" {
			continue
		}
		if v, ok := s.lookupEnv(name); ok && v != "" {
			return v, nil
		}
	}
	if err != nil && !errors.Is(err, gokeyring.ErrNotFound) {
		// Coffre-fort indisponible (Linux sans Secret Service…) : le message
		// ne contient que la référence.
		return "", fmt.Errorf("keyring : %s : coffre-fort indisponible et variable %s absente : %w", ref, EnvName(ref), ErrNotFound)
	}
	return "", fmt.Errorf("keyring : %s : %w", ref, ErrNotFound)
}

// Set enregistre un secret dans le coffre-fort.
func (s *Store) Set(_ context.Context, ref ports.SecretRef, value string) error {
	if err := check(ref); err != nil {
		return err
	}
	if value == "" {
		return errors.New("keyring : valeur vide")
	}
	if err := gokeyring.Set(Service, string(ref), value); err != nil {
		return fmt.Errorf("keyring : enregistrement de %s : %s", ref, redact(err.Error(), value))
	}
	return nil
}

// Delete supprime un secret du coffre-fort. Un secret absent n'est pas une
// erreur.
func (s *Store) Delete(_ context.Context, ref ports.SecretRef) error {
	if err := check(ref); err != nil {
		return err
	}
	if err := gokeyring.Delete(Service, string(ref)); err != nil && !errors.Is(err, gokeyring.ErrNotFound) {
		return fmt.Errorf("keyring : suppression de %s : %w", ref, err)
	}
	return nil
}

// Has indique si un secret est disponible, sans le renvoyer (affichage masqué
// dans les réglages).
func (s *Store) Has(ctx context.Context, ref ports.SecretRef) bool {
	_, err := s.Get(ctx, ref)
	return err == nil
}

// Mask renvoie une version affichable d'un secret : ses 4 derniers caractères.
func Mask(value string) string {
	if len(value) <= 8 {
		return "••••"
	}
	return "••••" + value[len(value)-4:]
}

func redact(msg, value string) string {
	if value == "" {
		return msg
	}
	return strings.ReplaceAll(msg, value, Mask(value))
}
