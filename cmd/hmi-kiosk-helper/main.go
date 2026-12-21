// hmi-kiosk-helper ist der kleine root-Helfer des Kiosk-Dienstes.
//
// Ohne Unterbefehl bedient er den Socket. Mit "net-boot" schreibt er beim Start das
// Ethernet-Profil aus der Datenpartition. Mit "update-guard" prüft er nach einer
// Aktivierung, ob die neue Version gesund meldet, und schaltet sonst zurück.
// Mit "web-policy" schreibt er vor dem Kiosk-Dienst die Chromium-Richtlinie mit den
// gespeicherten Ursprüngen der Web-Kacheln (das Abbild beginnt mit der aus dem Paket).
package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"hmikiosk/internal/config"
	"hmikiosk/internal/helper"
	"hmikiosk/internal/release"
	"hmikiosk/internal/secrets"
	"hmikiosk/internal/update"
)

const (
	defaultRoot   = "/data"
	defaultMarker = "/run/hmi-kiosk/healthy"
	guardTimeout  = 60 * time.Second

	defaultNetSaved = "/data/system/ethernet.json"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "net-boot" {
		netBootMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "web-policy" {
		webPolicyMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "update-guard" {
		guardMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "ssh-boot" {
		sshBootMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "ssh-auth" {
		os.Exit(sshAuthenticate(os.Stdin, os.Getenv("PAM_USER"), os.Getenv("PAM_SERVICE")))
	}
	serveMain()
}

func serveMain() {
	socket := flag.String("socket", "/run/hmi-kiosk-helper/helper.sock", "Pfad des Unix-Sockets")
	uid := flag.Int("uid", -1, "Benutzerkennung des Kiosk-Dienstes (erforderlich)")
	gid := flag.Int("gid", -1, "Gruppe des Sockets, -1 für unverändert")
	bootCfg := flag.String("boot-config", "/boot/firmware/config.txt", "Pfad der config.txt")
	ntpState := flag.String("ntp-state", "/data/system/ntp-server", "Datei für den dauerhaften NTP-Server")
	netSaved := flag.String("net-saved", defaultNetSaved, "Datei für die bestätigte Ethernet-Einstellung")
	webOrigins := flag.String("web-origins", "/data/system/web-origins", "Datei für die Ursprünge der Web-Kacheln (Chromium-Richtlinie)")
	root := flag.String("root", defaultRoot, "Wurzel der Datenpartition mit app/")
	sysRoot := flag.String("system-root", "/", "Wurzel des Systems (für /etc/hmi-kiosk/product)")
	marker := flag.String("marker", defaultMarker, "Gesundmarke des Dienstes")
	flag.Parse()
	if *uid < 0 {
		log.Fatal("-uid fehlt")
	}
	binary, err := productBinary(*sysRoot)
	if err != nil {
		log.Fatal(err)
	}

	e, err := helper.NewOSExec()
	if err != nil {
		log.Fatal(err)
	}
	out, err := helper.NewOSExecOut()
	if err != nil {
		log.Fatal(err)
	}
	srv := helper.NewServer(*socket, *uid, e, *bootCfg, update.Ops{Root: *root, Binary: binary})
	srv.SocketGID = *gid
	srv.NTPStatePath = *ntpState
	srv.WebOriginsStatePath = *webOrigins
	srv.LocalNetworkAccess = binary == release.PDHTerminal.Binary
	srv.SSHAvailable = binary == release.PDHTerminal.Binary
	srv.HealthyMarker = *marker
	srv.ReapplyNTPOnStart = true
	srv.ExecOut = out
	srv.Backup.HasTool = helper.OSHasTool
	srv.Backup.FilesDataDir = *root
	srv.Net.SavedPath = *netSaved
	srv.RecoverNetOnStart = true

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv.CleanupStale(ctx)
	if err := srv.Serve(ctx); err != nil {
		log.Fatal(err)
	}
}

func sshBootMain(args []string) {
	fs := flag.NewFlagSet("ssh-boot", flag.ExitOnError)
	state := fs.String("state", "/data/system/ssh-enabled", "Dauerhafter SSH-Status")
	sysRoot := fs.String("system-root", "/", "Wurzel des Systems (für /etc/hmi-kiosk/product)")
	fs.Parse(args)
	binary, err := productBinary(*sysRoot)
	if err != nil {
		log.Fatalf("SSH-Start: %v", err)
	}
	if binary != release.PDHTerminal.Binary {
		log.Fatal("SSH-Verwaltung ist für dieses Produkt nicht verfügbar")
	}
	e, err := helper.NewOSExec()
	if err != nil {
		log.Fatal(err)
	}
	srv := helper.NewServer("", 0, e, "", nil)
	srv.SSHAvailable = true
	srv.SSHStatePath = *state
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.SSHBoot(ctx); err != nil {
		log.Fatalf("SSH-Start: %v", err)
	}
}

func sshAuthenticate(input io.Reader, user, service string) int {
	binary, err := productBinary("/")
	if err != nil || binary != release.PDHTerminal.Binary || user != "terminal" {
		return 1
	}
	return verifySSHPassword(input, user, service, config.Open(defaultRoot), func() bool {
		enabled, err := helper.SSHAccessEnabled(defaultSSHState)
		return err == nil && enabled
	})
}

func verifySSHPassword(input io.Reader, user, service string, store *config.Store, sshEnabled func() bool) int {
	if user != "terminal" {
		return 1
	}
	if service != "sshd" && service != "sudo" {
		return 1
	}
	if service == "sshd" && (sshEnabled == nil || !sshEnabled()) {
		return 1
	}
	password, err := io.ReadAll(io.LimitReader(input, 1025))
	if err != nil || len(password) == 0 || len(password) > 1024 {
		return 1
	}
	defer clear(password)
	if password[len(password)-1] == '\n' {
		password = password[:len(password)-1]
		if len(password) > 0 && password[len(password)-1] == '\r' {
			password = password[:len(password)-1]
		}
	}
	if strings.ContainsRune(string(password), '\x00') {
		return 1
	}
	cfg, _, err := store.Load()
	if err != nil || cfg.Admin.PasswordHash == "" {
		return 1
	}
	if secrets.CheckPassword(cfg.Admin.PasswordHash, string(password)) {
		return 0
	}
	return 1
}

const defaultSSHState = "/data/system/ssh-enabled"

func guardMain(args []string) {
	fs := flag.NewFlagSet("update-guard", flag.ExitOnError)
	root := fs.String("root", defaultRoot, "Wurzel der Datenpartition mit app/")
	marker := fs.String("marker", defaultMarker, "Gesundmarke des Dienstes")
	sysRoot := fs.String("system-root", "/", "Wurzel des Systems (für /etc/hmi-kiosk/product)")
	fs.Parse(args)
	binary, err := productBinary(*sysRoot)
	if err != nil {
		log.Fatalf("Update-Wächter: %v", err)
	}

	e, err := helper.NewOSExec()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runGuard(ctx, *root, binary, *marker, guardTimeout, e); err != nil {
		log.Fatalf("Update-Wächter: %v", err)
	}
}

// runGuard wartet auf die Gesundmarke der aktivierten Version; bleibt sie aus,
// wird zurückgeschaltet und der Dienst neu gestartet.
func runGuard(ctx context.Context, root, binary, marker string, timeout time.Duration, e helper.Exec) error {
	return update.Guard(ctx, root, marker, timeout, func(ctx context.Context) error {
		log.Print("Update-Wächter: keine Gesundmeldung, schalte auf die vorherige Version zurück")
		if err := update.RollbackBinary(root, binary); err != nil {
			return err
		}
		// Nach mehreren Fehlstarts hätte systemd den Dienst gesperrt; reset-failed hebt das auf.
		if err := e(ctx, "systemctl", "reset-failed", "hmi-kiosk.service"); err != nil {
			log.Printf("Update-Wächter: reset-failed: %v", err)
		}
		return e(ctx, "systemctl", "restart", "hmi-kiosk.service")
	})
}

// netBootMain schreibt vor NetworkManager das Profil aus der bestätigten Ethernet-Einstellung
// (hmi-kiosk-network.service). Es endet immer mit 0: Das Netz darf daran nie hängen.
func netBootMain(args []string) {
	fs := flag.NewFlagSet("net-boot", flag.ContinueOnError)
	saved := fs.String("saved", defaultNetSaved, "Datei mit der bestätigten Ethernet-Einstellung")
	if err := fs.Parse(args); err != nil {
		log.Printf("net-boot: %v", err)
		return
	}
	helper.NetBoot(helper.NetConfig{SavedPath: *saved}, log.Printf)
}

// webPolicyMain läuft als ExecStartPre des Helfers, also vor hmi-kiosk.service. Es endet
// immer mit 0: Der Helfer und damit der Kiosk dürfen nie daran hängen. Im Fehlerfall gilt
// die Richtlinie aus dem Paket oder nur die festen Einträge (Web-Kacheln gesperrt).
func webPolicyMain(args []string) {
	fs := flag.NewFlagSet("web-policy", flag.ContinueOnError)
	policy := fs.String("policy", "/etc/chromium/policies/managed/hmi-kiosk.json", "Chromium-Richtlinie")
	state := fs.String("state", "/data/system/web-origins", "Gespeicherte Ursprünge der Web-Kacheln")
	sysRoot := fs.String("system-root", "/", "Wurzel des Systems (für /etc/hmi-kiosk/product)")
	if err := fs.Parse(args); err != nil {
		log.Printf("web-policy: %v", err)
		return
	}
	binary, err := productBinary(*sysRoot)
	if err != nil {
		log.Printf("web-policy: %v", err)
		return
	}
	if err := helper.ApplyWebPolicy(*policy, *state, binary == release.PDHTerminal.Binary); err != nil {
		log.Printf("web-policy: %v", err)
	}
}
