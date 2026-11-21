package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Registry est le registre des outils. Il est sûr pour un usage concurrent.
type Registry struct {
	mu       sync.RWMutex
	commands map[string]*command.Command
}

// New crée un registre vide.
func New() *Registry {
	return &Registry{commands: make(map[string]*command.Command)}
}

// Register ajoute des commandes. L'ajout est atomique : si une commande est
// invalide ou si un nom existe déjà, aucune n'est ajoutée.
func (r *Registry) Register(cmds ...*command.Command) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch := make(map[string]bool, len(cmds))
	for _, cmd := range cmds {
		if !cmd.Valid() {
			return errors.New("registry : commande non construite par le cœur")
		}
		name := cmd.Name()
		if _, exists := r.commands[name]; exists || batch[name] {
			return fmt.Errorf("registry : l'outil %q est déjà enregistré", name)
		}
		batch[name] = true
	}
	for _, cmd := range cmds {
		r.commands[cmd.Name()] = cmd
	}
	return nil
}

// UnregisterPrefix retire tous les outils d'un module ou d'un plugin
// (préfixe « docker » pour docker.list_containers…). Il renvoie le nombre
// d'outils retirés.
func (r *Registry) UnregisterPrefix(prefix string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for name := range r.commands {
		if strings.HasPrefix(name, prefix+".") {
			delete(r.commands, name)
			n++
		}
	}
	return n
}

// Tools renvoie la liste des outils à proposer au modèle, triée par nom. Les
// outils interdits par la configuration en vigueur en sont exclus.
func (r *Registry) Tools() []ports.ToolSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tools := make([]ports.ToolSpec, 0, len(r.commands))
	for _, cmd := range r.commands {
		if cmd.Forbidden() {
			continue
		}
		tools = append(tools, cmd.Spec().ToolSpec())
	}
	slices.SortFunc(tools, func(a, b ports.ToolSpec) int { return strings.Compare(a.Name, b.Name) })
	return tools
}

// Names renvoie le nom de tous les outils enregistrés, interdits compris,
// triés.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.commands))
	for name := range r.commands {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Execute exécute un appel d'outil du modèle à travers sa Command. Un outil
// inconnu donne un résultat unknown_tool, renvoyé au modèle ; un outil
// interdit est refusé par sa Command, même s'il n'a jamais été proposé.
func (r *Registry) Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error) {
	r.mu.RLock()
	cmd, ok := r.commands[call.Name]
	r.mu.RUnlock()
	if !ok {
		return command.Result{
			Status:   command.StatusUnknownTool,
			Decision: ports.DecisionNone,
			Note:     fmt.Sprintf("outil inconnu : %s", call.Name),
		}, nil
	}
	res, err := cmd.Execute(ctx, inv, call.Args)
	if err != nil {
		return res, fmt.Errorf("registry : %s : %w", call.Name, err)
	}
	return res, nil
}
