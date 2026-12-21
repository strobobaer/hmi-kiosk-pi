package main

import (
	"strings"
	"testing"

	"hmikiosk/internal/config"
	"hmikiosk/internal/secrets"
)

func TestVerifySSHPasswordUsesAdminPassword(t *testing.T) {
	const password = "Ein-starkes-Admin-Passwort"
	hash, err := secrets.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Admin.PasswordHash = hash
	store := config.Open(t.TempDir())
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}

	if got := verifySSHPassword(strings.NewReader(password+"\n"), "terminal", "sshd", store, func() bool { return true }); got != 0 {
		t.Fatal("Admin-Passwort bei aktiviertem SSH abgelehnt")
	}
	if got := verifySSHPassword(strings.NewReader("falsches-passwort"), "terminal", "sshd", store, func() bool { return true }); got == 0 {
		t.Fatal("falsches Passwort angenommen")
	}
	if got := verifySSHPassword(strings.NewReader(password), "terminal", "sshd", store, func() bool { return false }); got == 0 {
		t.Fatal("SSH-Anmeldung bei ausgeschaltetem Zugang angenommen")
	}
	if got := verifySSHPassword(strings.NewReader(password), "anderer", "sudo", store, nil); got == 0 {
		t.Fatal("anderer Benutzer angenommen")
	}
}
