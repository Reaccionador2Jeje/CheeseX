package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	ErrDockerUnavailable = errors.New("Docker CLI is unavailable")
	ErrNotManaged = errors.New("workload is not managed by CheeseX")
	namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,62}$`)
	imagePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,254}$`)
	portPattern = regexp.MustCompile(`^([1-9][0-9]{0,4}):([1-9][0-9]{0,4})/(tcp|udp)$`)
	envPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

type CreateRequest struct {
	Name string `json:"name"`
	Image string `json:"image"`
	CPUCores float64 `json:"cpu_cores"`
	MemoryMB int `json:"memory_mb"`
	Ports []string `json:"ports,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
}

type Workload struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
	Status string `json:"status"`
	Kind string `json:"kind"`
}

type Engine struct { docker string }

func New() *Engine { return &Engine{docker:"docker"} }

func (e *Engine) Available(ctx context.Context) error {
	_, err := e.run(ctx, "version", "--format", "{{.Server.Version}}")
	if err != nil { return fmt.Errorf("%w: %v", ErrDockerUnavailable, err) }
	return nil
}

func Validate(input CreateRequest) error {
	if !namePattern.MatchString(input.Name) { return errors.New("name must be 2-63 characters and contain only letters, numbers, dots, underscores or hyphens") }
	if !imagePattern.MatchString(input.Image) || strings.Contains(input.Image, "..") { return errors.New("invalid container image reference") }
	if input.CPUCores <= 0 || input.CPUCores > 64 { return errors.New("cpu_cores must be greater than 0 and at most 64") }
	if input.MemoryMB < 64 || input.MemoryMB > 262144 { return errors.New("memory_mb must be between 64 and 262144") }
	if len(input.Ports) > 32 { return errors.New("at most 32 port mappings are allowed") }
	for _, port := range input.Ports {
		m := portPattern.FindStringSubmatch(port)
		if m == nil { return fmt.Errorf("invalid port mapping %q; use containerPort:hostPort/tcp or /udp", port) }
		containerPort, _ := strconv.Atoi(m[1]); hostPort, _ := strconv.Atoi(m[2])
		if containerPort > 65535 || hostPort > 65535 { return fmt.Errorf("port mapping %q is outside the valid range", port) }
	}
	for key, value := range input.Environment {
		if !envPattern.MatchString(key) { return fmt.Errorf("invalid environment variable name %q", key) }
		if len(value) > 4096 || strings.ContainsRune(value, 0) { return fmt.Errorf("environment variable %q is too large or invalid", key) }
	}
	return nil
}

func (e *Engine) Create(ctx context.Context, input CreateRequest, kind string) (Workload, error) {
	if err := Validate(input); err != nil { return Workload{}, err }
	if kind != "container" && kind != "server" { return Workload{}, errors.New("invalid workload kind") }
	args := []string{"run", "-d", "--name", input.Name,
		"--label", "cheesex.managed=true", "--label", "cheesex.kind="+kind,
		"--restart", "unless-stopped", "--cpus", strconv.FormatFloat(input.CPUCores, 'f', -1, 64),
		"--memory", fmt.Sprintf("%dm", input.MemoryMB), "--memory-swap", fmt.Sprintf("%dm", input.MemoryMB),
		"--pids-limit", "256", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=64m"}
	for _, port := range input.Ports {
		parts := strings.SplitN(port, "/", 2)
		mapping := strings.SplitN(parts[0], ":", 2)
		args = append(args, "--publish", "127.0.0.1:"+mapping[1]+":"+mapping[0]+"/"+parts[1])
	}
	keys := make([]string, 0, len(input.Environment))
	for key := range input.Environment { keys = append(keys, key) }
	for _, key := range keys { args = append(args, "--env", key+"="+input.Environment[key]) }
	args = append(args, input.Image)
	output, err := e.run(ctx, args...)
	if err != nil { return Workload{}, fmt.Errorf("docker create failed: %w", err) }
	return Workload{ID:strings.TrimSpace(output), Name:input.Name, Image:input.Image, State:"running", Status:"created", Kind:kind}, nil
}

func (e *Engine) List(ctx context.Context) ([]Workload, error) {
	output, err := e.run(ctx, "ps", "-a", "--filter", "label=cheesex.managed=true", "--format", "{{json .}}")
	if err != nil { return nil, err }
	var result []Workload
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" { continue }
		var row struct { ID string `json:"ID"`; Names string `json:"Names"`; Image string `json:"Image"`; State string `json:"State"`; Status string `json:"Status"`; Labels string `json:"Labels"` }
		if err := json.Unmarshal([]byte(line), &row); err != nil { return nil, err }
		kind := "container"; if strings.Contains(row.Labels, "cheesex.kind=server") { kind = "server" }
		result = append(result, Workload{ID:row.ID, Name:row.Names, Image:row.Image, State:row.State, Status:row.Status, Kind:kind})
	}
	return result, nil
}

func (e *Engine) Action(ctx context.Context, id, action string) error {
	if !validID(id) { return errors.New("invalid workload id") }
	switch action {
	case "start", "stop", "restart":
	default: return errors.New("unsupported workload action")
	}
	if err := e.ensureManaged(ctx, id); err != nil { return err }
	_, err := e.run(ctx, action, id)
	return err
}

func (e *Engine) Delete(ctx context.Context, id string) error {
	if !validID(id) { return errors.New("invalid workload id") }
	if err := e.ensureManaged(ctx, id); err != nil { return err }
	_, err := e.run(ctx, "rm", "--force", id)
	return err
}

func (e *Engine) ensureManaged(ctx context.Context, id string) error {
	output, err := e.run(ctx, "inspect", "--format", "{{ index .Config.Labels \"cheesex.managed\" }}", id)
	if err != nil { return err }
	if strings.TrimSpace(output) != "true" { return ErrNotManaged }
	return nil
}

func validID(id string) bool { return namePattern.MatchString(id) || (len(id) >= 3 && len(id) <= 64 && regexp.MustCompile(`^[a-fA-F0-9]+package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	ErrDockerUnavailable = errors.New("Docker CLI is unavailable")
	ErrNotManaged = errors.New("workload is not managed by CheeseX")
	namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,62}$`)
	imagePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,254}$`)
	portPattern = regexp.MustCompile(`^([1-9][0-9]{0,4}):([1-9][0-9]{0,4})/(tcp|udp)$`)
	envPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

type CreateRequest struct {
	Name string `json:"name"`
	Image string `json:"image"`
	CPUCores float64 `json:"cpu_cores"`
	MemoryMB int `json:"memory_mb"`
	Ports []string `json:"ports,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
}

type Workload struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
	Status string `json:"status"`
	Kind string `json:"kind"`
}

type Engine struct { docker string }

func New() *Engine { return &Engine{docker:"docker"} }

func (e *Engine) Available(ctx context.Context) error {
	_, err := e.run(ctx, "version", "--format", "{{.Server.Version}}")
	if err != nil { return fmt.Errorf("%w: %v", ErrDockerUnavailable, err) }
	return nil
}

func Validate(input CreateRequest) error {
	if !namePattern.MatchString(input.Name) { return errors.New("name must be 2-63 characters and contain only letters, numbers, dots, underscores or hyphens") }
	if !imagePattern.MatchString(input.Image) || strings.Contains(input.Image, "..") { return errors.New("invalid container image reference") }
	if input.CPUCores <= 0 || input.CPUCores > 64 { return errors.New("cpu_cores must be greater than 0 and at most 64") }
	if input.MemoryMB < 64 || input.MemoryMB > 262144 { return errors.New("memory_mb must be between 64 and 262144") }
	if len(input.Ports) > 32 { return errors.New("at most 32 port mappings are allowed") }
	for _, port := range input.Ports {
		m := portPattern.FindStringSubmatch(port)
		if m == nil { return fmt.Errorf("invalid port mapping %q; use containerPort:hostPort/tcp or /udp", port) }
		containerPort, _ := strconv.Atoi(m[1]); hostPort, _ := strconv.Atoi(m[2])
		if containerPort > 65535 || hostPort > 65535 { return fmt.Errorf("port mapping %q is outside the valid range", port) }
	}
	for key, value := range input.Environment {
		if !envPattern.MatchString(key) { return fmt.Errorf("invalid environment variable name %q", key) }
		if len(value) > 4096 || strings.ContainsRune(value, 0) { return fmt.Errorf("environment variable %q is too large or invalid", key) }
	}
	return nil
}

func (e *Engine) Create(ctx context.Context, input CreateRequest, kind string) (Workload, error) {
	if err := Validate(input); err != nil { return Workload{}, err }
	if kind != "container" && kind != "server" { return Workload{}, errors.New("invalid workload kind") }
	args := []string{"run", "-d", "--name", input.Name,
		"--label", "cheesex.managed=true", "--label", "cheesex.kind="+kind,
		"--restart", "unless-stopped", "--cpus", strconv.FormatFloat(input.CPUCores, 'f', -1, 64),
		"--memory", fmt.Sprintf("%dm", input.MemoryMB), "--memory-swap", fmt.Sprintf("%dm", input.MemoryMB),
		"--pids-limit", "256", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=64m"}
	for _, port := range input.Ports {
		parts := strings.SplitN(port, "/", 2)
		mapping := strings.SplitN(parts[0], ":", 2)
		args = append(args, "--publish", "127.0.0.1:"+mapping[1]+":"+mapping[0]+"/"+parts[1])
	}
	keys := make([]string, 0, len(input.Environment))
	for key := range input.Environment { keys = append(keys, key) }
	for _, key := range keys { args = append(args, "--env", key+"="+input.Environment[key]) }
	args = append(args, input.Image)
	output, err := e.run(ctx, args...)
	if err != nil { return Workload{}, fmt.Errorf("docker create failed: %w", err) }
	return Workload{ID:strings.TrimSpace(output), Name:input.Name, Image:input.Image, State:"running", Status:"created", Kind:kind}, nil
}

func (e *Engine) List(ctx context.Context) ([]Workload, error) {
	output, err := e.run(ctx, "ps", "-a", "--filter", "label=cheesex.managed=true", "--format", "{{json .}}")
	if err != nil { return nil, err }
	var result []Workload
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" { continue }
		var row struct { ID string `json:"ID"`; Names string `json:"Names"`; Image string `json:"Image"`; State string `json:"State"`; Status string `json:"Status"`; Labels string `json:"Labels"` }
		if err := json.Unmarshal([]byte(line), &row); err != nil { return nil, err }
		kind := "container"; if strings.Contains(row.Labels, "cheesex.kind=server") { kind = "server" }
		result = append(result, Workload{ID:row.ID, Name:row.Names, Image:row.Image, State:row.State, Status:row.Status, Kind:kind})
	}
	return result, nil
}

func (e *Engine) Action(ctx context.Context, id, action string) error {
	if !validID(id) { return errors.New("invalid workload id") }
	switch action {
	case "start", "stop", "restart":
	default: return errors.New("unsupported workload action")
	}
	if err := e.ensureManaged(ctx, id); err != nil { return err }
	_, err := e.run(ctx, action, id)
	return err
}

func (e *Engine) Delete(ctx context.Context, id string) error {
	if !validID(id) { return errors.New("invalid workload id") }
	if err := e.ensureManaged(ctx, id); err != nil { return err }
	_, err := e.run(ctx, "rm", "--force", id)
	return err
}

func (e *Engine) ensureManaged(ctx context.Context, id string) error {
	output, err := e.run(ctx, "inspect", "--format", "{{ index .Config.Labels \"cheesex.managed\" }}", id)
	if err != nil { return err }
	if strings.TrimSpace(output) != "true" { return ErrNotManaged }
	return nil
}

).MatchString(id)) }

func (e *Engine) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute); defer cancel()
	cmd := exec.CommandContext(ctx, e.docker, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) { return "", ErrDockerUnavailable }
		return "", fmt.Errorf("%s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}
