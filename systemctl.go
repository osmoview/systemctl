package systemctl

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

const (
	systemctlExec      = "systemctl"
	defaultServicesDir = "/etc/systemd/system/"
	userServicesDir    = ".local/share/systemd/user/"
)

var ErrUnitUnused = errors.New("unit unused")
var ErrUnitIsNotActive = errors.New("unit is not active")
var ErrNoSuchUnit = errors.New("no such unit")

// Unit of the systemd
type Unit struct {
	Unit        string `json:"unit"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
}

func (u Unit) Match(s string) bool {
	return strings.Contains(strings.ToLower(u.Unit), s) ||
		strings.Contains(strings.ToLower(u.Description), s) ||
		strings.EqualFold(u.Load, s) ||
		strings.EqualFold(u.Active, s) ||
		strings.EqualFold(u.Sub, s)
}

type Systemctl struct {
	Dir    string `json:"dir" yaml:"dir"`
	AsUser bool   `json:"asuser" yaml:"asuser"`
}

// NewAuto returns NewDefault for root or NewAsUser for non root users
func NewAuto() *Systemctl {
	u, err := user.Current()
	if err == nil && u.Uid != "0" {
		return NewAsUser()
	}

	return NewDefault()
}

// NewDefault returns default systemctl instance accessible from the root
// use "/etc/systemd/system/" directory
func NewDefault() *Systemctl {
	return &Systemctl{
		Dir: defaultServicesDir,
	}
}

// NewAsUser returns systemctl instance accessible from the current user
// by default use ".local/share/systemd/user/" directory
func NewAsUser() *Systemctl {
	return &Systemctl{
		Dir:    resolveUserDir(),
		AsUser: true,
	}
}

// Init systemctl instance in relation to the specified data
func (s *Systemctl) Init() {
	if s.Dir == "" {
		if s.AsUser {
			s.Dir = resolveUserDir()
		} else {
			s.Dir = defaultServicesDir
		}
	}
}

func resolveUserDir() string {
	dir, _ := os.UserHomeDir()
	if dir == "" {
		dir = "~"
	}

	return filepath.Join(dir, userServicesDir)
}

// Units returns list of units
func (s *Systemctl) Units(search string) (list []Unit, err error) {
	out, err := s.execSystemctlPlain("list-units", "--type=service", "--all")
	if err != nil {
		return list, err
	}

	search = strings.ToLower(search)

	scan := bufio.NewScanner(bytes.NewReader(out))
	for scan.Scan() {
		line := scan.Text()

		if search != "" && !strings.Contains(strings.ToLower(line), search) {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 4 {
			log.Println("[WARN] invalid line", fields, len(fields))
			continue
		}

		unit := Unit{
			Unit:        fields[0],
			Load:        fields[1],
			Active:      fields[2],
			Sub:         fields[3],
			Description: strings.Join(fields[4:], " "),
		}

		if !unit.Match(search) {
			continue
		}

		list = append(list, unit)
	}

	return list, scan.Err()
}

func (s *Systemctl) Unit(name string) (unit Unit, err error) {
	out, err := s.execSystemctlPlain("list-units", "--type=service", "--all", name)
	if err != nil {
		return unit, err
	}

	line := strings.TrimSpace(string(out))
	if line == "" {
		return unit, errors.New("unit not found")
	}

	fields := strings.Fields(line)
	if len(fields) < 4 {
		return unit, fmt.Errorf("invalid response: \"%s\"", out)
	}

	return Unit{
		Unit:        fields[0],
		Load:        fields[1],
		Active:      fields[2],
		Sub:         fields[3],
		Description: strings.Join(fields[4:], " "),
	}, nil
}

// Start service
func (s *Systemctl) Start(name string) (string, error) {
	return s.execSystemctl("start", name)
}

// Stop service
func (s *Systemctl) Stop(name string) (string, error) {
	return s.execSystemctl("stop", name)
}

// Restart service
func (s *Systemctl) Restart(name string) (string, error) {
	return s.execSystemctl("restart", name)
}

// Enable service to autorin with the OS
func (s *Systemctl) Enable(name string) (string, error) {
	return s.execSystemctl("enable", name)
}

// Disable service from autorun
func (s *Systemctl) Disable(name string) (string, error) {
	return s.execSystemctl("disable", name)
}

// Status returns status of the service
func (s *Systemctl) Status(name string) (string, error) {
	out, err := s.execSystemctl("status", name)
	if exiterr, ok := err.(*exec.ExitError); ok {
		switch exiterr.ExitCode() {
		case 2:
			return out, ErrUnitUnused
		case 3:
			return out, nil
		case 4:
			return out, ErrNoSuchUnit
		}
	}

	return out, nil
}

func (s *Systemctl) Show(name string) (props map[string]string, err error) {
	out, err := s.execSystemctl("show", name)
	if err != nil {
		return props, err
	}

	props = make(map[string]string)

	scan := bufio.NewScanner(bytes.NewReader([]byte(out)))
	for scan.Scan() {
		ss := strings.SplitN(scan.Text(), "=", 2)
		if len(ss) != 2 {
			continue
		}

		props[ss[0]] = ss[1]
	}

	return
}

func (s *Systemctl) DaemonReload() (string, error) {
	return s.execSystemctl("daemon-reload")
}

func (s *Systemctl) ResetFailed() (string, error) {
	return s.execSystemctl("reset-failed")
}

// Remove service file and execute daemon reload
func (s *Systemctl) Remove(name string) (string, error) {
	name = checkServiceExtension(name)

	if err := os.Remove(filepath.Join(s.Dir, name)); err != nil {
		return "", err
	}

	return s.DaemonReload()
}

func (s *Systemctl) SaveService(name string, serv Service) error {
	fp := filepath.Join(s.Dir, checkServiceExtension(name))

	f, err := os.OpenFile(fp, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0666)
	if err != nil {
		return err
	}
	defer f.Close()

	return serv.WriteServiceFile(f)
}

func (s *Systemctl) Journal() Journalctl {
	return Journalctl{AsUser: s.AsUser}
}

//
//
//

func (s *Systemctl) execSystemctlJSON(v interface{}, args ...string) error {
	args = append(args, "--output", "json")
	if s.AsUser {
		args = append(args, "--user")
	}

	out, err := exec.Command(systemctlExec, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s, %v", out, err)
	}

	return json.Unmarshal(out, &v)
}

func (s *Systemctl) execSystemctlPlain(args ...string) ([]byte, error) {
	args = append(args, "--plain", "--no-legend")
	if s.AsUser {
		args = append(args, "--user")
	}

	out, err := exec.Command(systemctlExec, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s, %v", out, err)
	}

	return out, nil
}

func (s *Systemctl) execSystemctl(args ...string) (string, error) {
	args = append(args, "--no-ask-password")
	if s.AsUser {
		args = append(args, "--user")
	}

	out, err := exec.Command(systemctlExec, args...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s, %v", out, err)
	}

	return string(out), nil
}
