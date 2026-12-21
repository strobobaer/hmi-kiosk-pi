package pdhterminal

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hmikiosk/internal/web"
)

const sshEnabledFile = "ssh-enabled"

type sshView struct {
	Enabled bool
	Notice  string
}

func (p *adminProduct) sshEnabled() (bool, error) {
	path := filepath.Join(p.dataDir, "system", sshEnabledFile)
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, errors.New("SSH-Status ist keine reguläre Datei")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(string(b)) {
	case "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, errors.New("SSH-Status ist ungültig")
	}
}

func (p *adminProduct) renderSSH(f web.AdminFrame, w http.ResponseWriter, status int, errMsg, notice string) {
	enabled, err := p.sshEnabled()
	if err != nil {
		f.Render(w, http.StatusInternalServerError, "ssh", "ssh", "SSH", err.Error(), sshView{})
		return
	}
	f.Render(w, status, "ssh", "ssh", "SSH", errMsg, sshView{Enabled: enabled, Notice: notice})
}

func (p *adminProduct) sshPage(f web.AdminFrame, w http.ResponseWriter, _ *http.Request) {
	p.renderSSH(f, w, http.StatusOK, "", "")
}

func (p *adminProduct) sshSettings(f web.AdminFrame, w http.ResponseWriter, r *http.Request) {
	var enabled bool
	switch r.PostFormValue("enabled") {
	case "0":
	case "1":
		enabled = true
	default:
		p.renderSSH(f, w, http.StatusBadRequest, "SSH-Einstellung ungültig.", "")
		return
	}
	cmd := "ssh-disable"
	notice := "SSH ausgeschaltet."
	if enabled {
		cmd = "ssh-enable"
		notice = "SSH eingeschaltet."
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := f.Helper().Call(ctx, cmd, ""); err != nil {
		p.renderSSH(f, w, http.StatusBadGateway, err.Error(), "")
		return
	}
	f.Logf("SSH-Zugang %s", map[bool]string{true: "eingeschaltet", false: "ausgeschaltet"}[enabled])
	p.renderSSH(f, w, http.StatusOK, "", notice)
}
