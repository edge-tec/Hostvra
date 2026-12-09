package handlers

import (
	"strings"
	"testing"
)

func TestRenderRuntimeNginxConf(t *testing.T) {
	conf := renderRuntimeNginxConf("api.example.com", "http://127.0.0.1:3000", true)
	for _, want := range []string{
		"server_name api.example.com;",
		"proxy_pass http://127.0.0.1:3000;",
		"proxy_set_header Upgrade $http_upgrade;",
		"proxy_set_header Connection \"upgrade\";",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("expected %q in rendered nginx config", want)
		}
	}

	confNoWS := renderRuntimeNginxConf("app.example.com", "http://127.0.0.1:8000", false)
	if strings.Contains(confNoWS, "Upgrade") {
		t.Errorf("did not expect WebSocket headers when websocket=false")
	}
}
