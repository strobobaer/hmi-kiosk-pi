package pdhterminal

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"hmikiosk/internal/web"
)

type terminalView struct {
	Action string
	Output string
}

type diagnostic struct {
	label string
	name  string
	args  []string
}

var diagnostics = map[string]diagnostic{
	"health":  {label: "Dienststatus", name: "systemctl", args: []string{"is-active", "hmi-kiosk.service"}},
	"network": {label: "Netzwerkadressen", name: "ip", args: []string{"-brief", "address"}},
	"storage": {label: "Speicherplatz", name: "df", args: []string{"-h", "/", "/data"}},
	"uptime":  {label: "Laufzeit", name: "uptime", args: []string{"-p"}},
}

func (p *adminProduct) renderTerminal(f web.AdminFrame, w http.ResponseWriter, status int, errMsg string, v terminalView) {
	f.Render(w, status, "terminal", "terminal", "Diagnose", errMsg, v)
}

func (p *adminProduct) terminalPage(f web.AdminFrame, w http.ResponseWriter, _ *http.Request) {
	p.renderTerminal(f, w, http.StatusOK, "", terminalView{})
}

func (p *adminProduct) terminalDiagnose(f web.AdminFrame, w http.ResponseWriter, r *http.Request) {
	action := r.PostFormValue("action")
	d, ok := diagnostics[action]
	if !ok {
		p.renderTerminal(f, w, http.StatusBadRequest, "Diese Diagnose ist nicht verfügbar.", terminalView{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, d.name, d.args...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil && text == "" {
		p.renderTerminal(f, w, http.StatusInternalServerError, fmt.Sprintf("%s fehlgeschlagen: %v", d.label, err), terminalView{Action: action})
		return
	}
	if len(text) > 8<<10 {
		text = text[:8<<10] + "\n… Ausgabe gekürzt"
	}
	if err != nil {
		text += "\n" + d.label + ": " + err.Error()
	}
	p.renderTerminal(f, w, http.StatusOK, "", terminalView{Action: action, Output: text})
}
