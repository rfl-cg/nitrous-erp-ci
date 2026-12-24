package config

import "testing"

func TestHostDaMetaNaoEscapaPorPontoFinalNemSubdominio(t *testing.T) {
	for _, h := range []string{"graph.facebook.com", "graph.facebook.com.", "GRAPH.Facebook.COM", "facebook.com", "fb.com", "graph.whatsapp.com", "x.whatsapp.net", "cdn.facebook.net"} {
		if !hostDaMeta(h) {
			t.Errorf("%q é da Meta", h)
		}
	}
	for _, h := range []string{"127.0.0.1", "localhost", "nitrous-api", "notfacebook.com", "facebook.com.example.test", "fb.com.test"} {
		if hostDaMeta(h) {
			t.Errorf("%q não é da Meta", h)
		}
	}
}
