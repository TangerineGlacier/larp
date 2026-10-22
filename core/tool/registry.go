package tool

import (
	"errors"
	"fmt"
	"regexp"
	"sync"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// ErrDuplicateTool is returned by Registry.Add when the name is already registered.
var ErrDuplicateTool = errors.New("tool already registered")

var namePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

// Registry is the standard contract.ToolRegistry. It is safe for concurrent use.
type Registry struct {
	mu       sync.RWMutex
	tools    []contract.Tool
	onChange []func()
}

var _ contract.ToolRegistry = (*Registry)(nil)

// NewRegistry returns a registry holding tools, in order. It fails like Add.
func NewRegistry(tools ...contract.Tool) (*Registry, error) {
	r := &Registry{}
	for _, t := range tools {
		if err := r.Add(t); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// CheckTool reports whether a tool's spec is acceptable: a valid name, a description, and
// an input schema that compiles and describes a JSON object.
func CheckTool(t contract.Tool) error {
	if t == nil {
		return errors.New("tool is nil")
	}
	spec := t.Spec()
	if !namePattern.MatchString(spec.Name) {
		return fmt.Errorf("tool name %q must match %s", spec.Name, namePattern)
	}
	if spec.Description == "" {
		return fmt.Errorf("tool %q has no description", spec.Name)
	}
	if _, err := compileSchema(spec.InputSchema); err != nil {
		return fmt.Errorf("tool %q: %w", spec.Name, err)
	}
	return nil
}

// Add registers t. It fails if t is invalid (see CheckTool) or its name is taken.
func (r *Registry) Add(t contract.Tool) error {
	if err := CheckTool(t); err != nil {
		return err
	}
	r.mu.Lock()
	name := t.Spec().Name
	if r.indexLocked(name) >= 0 {
		r.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrDuplicateTool, name)
	}
	r.tools = append(r.tools, t)
	r.mu.Unlock()
	r.changed()
	return nil
}

// Replace registers t, overriding a tool with the same name in place (or appending it).
func (r *Registry) Replace(t contract.Tool) error {
	if err := CheckTool(t); err != nil {
		return err
	}
	r.mu.Lock()
	if i := r.indexLocked(t.Spec().Name); i >= 0 {
		r.tools[i] = t
	} else {
		r.tools = append(r.tools, t)
	}
	r.mu.Unlock()
	r.changed()
	return nil
}

// Remove unregisters the named tool and reports whether it existed.
func (r *Registry) Remove(name string) bool {
	r.mu.Lock()
	i := r.indexLocked(name)
	if i >= 0 {
		r.tools = append(r.tools[:i:i], r.tools[i+1:]...)
	}
	r.mu.Unlock()
	if i >= 0 {
		r.changed()
	}
	return i >= 0
}

// Get returns the named tool.
func (r *Registry) Get(name string) (contract.Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if i := r.indexLocked(name); i >= 0 {
		return r.tools[i], true
	}
	return nil, false
}

// List returns the tools in registration order.
func (r *Registry) List() []contract.Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]contract.Tool(nil), r.tools...)
}

// Specs returns the tool declarations in registration order.
func (r *Registry) Specs() []contract.ToolSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	specs := make([]contract.ToolSpec, len(r.tools))
	for i, t := range r.tools {
		specs[i] = t.Spec()
	}
	return specs
}

// OnChange registers fn to run after every Add, Replace, or Remove (for example to rebuild
// the system prompt). fn runs on the mutating goroutine, outside the registry lock.
func (r *Registry) OnChange(fn func()) {
	r.mu.Lock()
	r.onChange = append(r.onChange, fn)
	r.mu.Unlock()
}

func (r *Registry) changed() {
	r.mu.RLock()
	fns := append([]func(){}, r.onChange...)
	r.mu.RUnlock()
	for _, fn := range fns {
		fn()
	}
}

func (r *Registry) indexLocked(name string) int {
	for i, t := range r.tools {
		if t.Spec().Name == name {
			return i
		}
	}
	return -1
}
