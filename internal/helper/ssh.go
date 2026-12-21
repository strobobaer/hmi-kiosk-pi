package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

func SSHAccessEnabled(path string) (bool, error) {
	b, err := readStateFile(path, 8)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(string(b)) {
	case "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, errors.New("SSH-Status ungültig")
	}
}

func (s *Server) sshEnable(ctx context.Context, _ string) error {
	return s.setSSH(ctx, true)
}

func (s *Server) sshDisable(ctx context.Context, _ string) error {
	return s.setSSH(ctx, false)
}

func (s *Server) setSSH(ctx context.Context, enabled bool) error {
	if !s.SSHAvailable {
		return errors.New("SSH-Verwaltung ist für dieses Produkt nicht verfügbar")
	}
	old, err := SSHAccessEnabled(s.SSHStatePath)
	if err != nil {
		return fmt.Errorf("SSH-Status nicht lesbar: %v", err)
	}
	state := "0\n"
	action := "stop"
	if enabled {
		state, action = "1\n", "start"
		if err := s.run(ctx, "ssh-keygen", "-A"); err != nil {
			return err
		}
	}
	if err := writeStateFile(s.SSHStatePath, []byte(state)); err != nil {
		return fmt.Errorf("SSH-Status nicht speicherbar: %v", err)
	}
	if err := s.run(ctx, "systemctl", action, "ssh.service"); err != nil {
		previous := "0\n"
		if old {
			previous = "1\n"
		}
		if restoreErr := writeStateFile(s.SSHStatePath, []byte(previous)); restoreErr != nil {
			return fmt.Errorf("%v; vorheriger SSH-Status nicht wiederherstellbar: %v", err, restoreErr)
		}
		return err
	}
	return nil
}

// SSHBoot stellt nach jedem Start den dauerhaften SSH-Status wieder her. SSH-Hostkeys
// entstehen nur auf dem Gerät und nur dann, wenn SSH tatsächlich eingeschaltet ist.
func (s *Server) SSHBoot(ctx context.Context) error {
	if !s.SSHAvailable {
		return errors.New("SSH-Verwaltung ist für dieses Produkt nicht verfügbar")
	}
	enabled, err := SSHAccessEnabled(s.SSHStatePath)
	if err != nil {
		return fmt.Errorf("SSH-Status nicht lesbar: %v", err)
	}
	if !enabled {
		return s.run(ctx, "systemctl", "stop", "ssh.service")
	}
	if err := s.run(ctx, "ssh-keygen", "-A"); err != nil {
		return err
	}
	return s.run(ctx, "systemctl", "start", "ssh.service")
}
