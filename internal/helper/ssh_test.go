package helper

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSSHAccessRequiresPDHTerminal(t *testing.T) {
	e := newEnv(t, "")
	e.srv.SSHStatePath = filepath.Join(e.dir, "data", "system", "ssh-enabled")
	if err := e.srv.Dispatch(context.Background(), CmdSSHEnable, ""); err == nil {
		t.Fatal("SSH-Verwaltung ohne Produktfreigabe angenommen")
	}
	if got := e.fx.got(); len(got) != 0 {
		t.Fatalf("Befehle ausgeführt: %v", got)
	}
}

func TestSSHEnableDisablePersistsState(t *testing.T) {
	e := newEnv(t, "")
	e.srv.SSHAvailable = true
	e.srv.SSHStatePath = filepath.Join(e.dir, "data", "system", "ssh-enabled")

	if err := e.srv.Dispatch(context.Background(), CmdSSHEnable, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := SSHAccessEnabled(e.srv.SSHStatePath); err != nil || !got {
		t.Fatalf("eingeschalteter Status: %v %v", got, err)
	}
	if err := e.srv.Dispatch(context.Background(), CmdSSHDisable, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := SSHAccessEnabled(e.srv.SSHStatePath); err != nil || got {
		t.Fatalf("ausgeschalteter Status: %v %v", got, err)
	}
	if got, want := e.fx.got(), []string{"ssh-keygen -A", "systemctl start ssh.service", "systemctl stop ssh.service"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Aufrufe: %v, erwartet %v", got, want)
	}
}

func TestSSHStartFailureRestoresDisabledState(t *testing.T) {
	e := newEnv(t, "")
	e.srv.SSHAvailable = true
	e.srv.SSHStatePath = filepath.Join(e.dir, "data", "system", "ssh-enabled")
	e.fx.fail["systemctl start ssh.service"] = errors.New("nicht installiert")
	if err := e.srv.Dispatch(context.Background(), CmdSSHEnable, ""); err == nil {
		t.Fatal("Startfehler verschluckt")
	}
	if got, err := SSHAccessEnabled(e.srv.SSHStatePath); err != nil || got {
		t.Fatalf("SSH trotz Startfehler aktiviert: %v %v", got, err)
	}
}

func TestSSHHostKeyFailureDoesNotEnableSSH(t *testing.T) {
	e := newEnv(t, "")
	e.srv.SSHAvailable = true
	e.srv.SSHStatePath = filepath.Join(e.dir, "data", "system", "ssh-enabled")
	e.fx.fail["ssh-keygen -A"] = errors.New("hostkey fehlgeschlagen")
	if err := e.srv.Dispatch(context.Background(), CmdSSHEnable, ""); err == nil {
		t.Fatal("Hostkey-Fehler verschluckt")
	}
	if got, err := SSHAccessEnabled(e.srv.SSHStatePath); err != nil || got {
		t.Fatalf("SSH trotz Hostkey-Fehler aktiviert: %v %v", got, err)
	}
	if got, want := e.fx.got(), []string{"ssh-keygen -A"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Aufrufe: %v, erwartet %v", got, want)
	}

	if err := writeStateFile(e.srv.SSHStatePath, []byte("1\n")); err != nil {
		t.Fatal(err)
	}
	e.fx.calls = nil
	if err := e.srv.Dispatch(context.Background(), CmdSSHEnable, ""); err == nil {
		t.Fatal("Hostkey-Fehler bei bereits aktiviertem SSH verschluckt")
	}
	if got, err := SSHAccessEnabled(e.srv.SSHStatePath); err != nil || !got {
		t.Fatalf("vorheriger SSH-Status nicht erhalten: %v %v", got, err)
	}
	if got, want := e.fx.got(), []string{"ssh-keygen -A"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Aufrufe bei bereits aktiviertem SSH: %v, erwartet %v", got, want)
	}
}

func TestSSHBootGeneratesHostKeysOnlyWhenEnabled(t *testing.T) {
	e := newEnv(t, "")
	e.srv.SSHAvailable = true
	e.srv.SSHStatePath = filepath.Join(e.dir, "data", "system", "ssh-enabled")
	if err := e.srv.SSHBoot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := e.fx.got(), []string{"systemctl stop ssh.service"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SSH aus: %v, erwartet %v", got, want)
	}
	e.fx.calls = nil
	if err := writeStateFile(e.srv.SSHStatePath, []byte("1\n")); err != nil {
		t.Fatal(err)
	}
	if err := e.srv.SSHBoot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := e.fx.got(), []string{"ssh-keygen -A", "systemctl start ssh.service"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SSH an: %v, erwartet %v", got, want)
	}
}
