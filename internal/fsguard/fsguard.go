// Package fsguard contrôle les chemins demandés par le module fichiers.
//
// Un chemin n'est accepté que s'il se trouve dans un dossier autorisé par
// l'utilisateur, et jamais dans une zone protégée (configuration, plugins,
// base, journal : liste codée dans le cœur, non configurable), même si cette
// zone est à l'intérieur d'un dossier autorisé. Les chemins relatifs, « .. »,
// « ~ » et les liens symboliques sont résolus avant le contrôle.
package fsguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Erreurs de contrôle.
var (
	ErrOutside   = errors.New("chemin hors des dossiers autorisés")
	ErrProtected = errors.New("chemin dans une zone protégée de l'application")
	ErrNoFolder  = errors.New("aucun dossier autorisé")
)

// Access est la nature de l'accès demandé.
type Access int

// Accès possibles.
const (
	Read Access = iota
	// Write couvre création, modification, déplacement et suppression : un
	// dossier qui contient une zone protégée est aussi refusé.
	Write
)

// Guard contrôle les chemins.
type Guard struct {
	allowed   []string
	protected []string
}

// New crée un garde. Les dossiers sont résolus (liens symboliques compris) une
// fois pour toutes.
func New(allowed, protected []string) (*Guard, error) {
	g := &Guard{}
	for _, p := range allowed {
		r, err := resolve(p, "")
		if err != nil {
			return nil, fmt.Errorf("fsguard : dossier autorisé %q : %w", p, err)
		}
		g.allowed = append(g.allowed, r)
	}
	for _, p := range protected {
		r, err := resolve(p, "")
		if err != nil {
			return nil, fmt.Errorf("fsguard : zone protégée %q : %w", p, err)
		}
		g.protected = append(g.protected, r)
	}
	return g, nil
}

// Check résout un chemin et vérifie qu'il est accessible. Un chemin relatif
// est relatif au premier dossier autorisé. Il renvoie le chemin résolu, à
// utiliser pour l'accès réel.
func (g *Guard) Check(path string, access Access) (string, error) {
	if len(g.allowed) == 0 {
		return "", ErrNoFolder
	}
	resolved, err := resolve(path, g.allowed[0])
	if err != nil {
		return "", fmt.Errorf("fsguard : %w", err)
	}
	for _, p := range g.protected {
		if within(resolved, p) || (access == Write && within(p, resolved)) {
			return "", fmt.Errorf("fsguard : %s : %w", path, ErrProtected)
		}
	}
	for _, a := range g.allowed {
		if within(resolved, a) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("fsguard : %s : %w", path, ErrOutside)
}

// OutsideProtected resolves a path the user chose outside of any allowed
// folder (an attachment picked in the native dialog) and refuses it, with
// ErrProtected, when it is in a protected zone. It returns the resolved
// path, to use for the actual access.
func OutsideProtected(path string, protected []string) (string, error) {
	resolved, err := resolve(path, "")
	if err != nil {
		return "", fmt.Errorf("fsguard : %w", err)
	}
	for _, p := range protected {
		zone, err := resolve(p, "")
		if err != nil {
			return "", fmt.Errorf("fsguard : zone protégée %q : %w", p, err)
		}
		if within(resolved, zone) {
			return "", fmt.Errorf("fsguard : %s : %w", path, ErrProtected)
		}
	}
	return resolved, nil
}

// resolve rend un chemin absolu, nettoyé, sans lien symbolique. Pour un chemin
// qui n'existe pas encore (création), le plus long préfixe existant est résolu
// et le reste lui est ajouté.
func resolve(path, base string) (string, error) {
	if path == "" {
		return "", errors.New("chemin vide")
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("dossier personnel : %w", err)
		}
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		if base == "" {
			abs, err := filepath.Abs(path)
			if err != nil {
				return "", fmt.Errorf("chemin absolu : %w", err)
			}
			path = abs
		} else {
			path = filepath.Join(base, path)
		}
	}
	path = filepath.Clean(path)

	existing, rest := path, ""
	for {
		real, err := filepath.EvalSymlinks(existing)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("résolution : %w", err)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return path, nil
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
}

// within indique si path est dir ou se trouve dessous.
func within(path, dir string) bool {
	rel, err := filepath.Rel(fold(dir), fold(path))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// fold ignore la casse sur les systèmes de fichiers qui l'ignorent par défaut.
func fold(p string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}
