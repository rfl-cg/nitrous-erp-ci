package app_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/config"
)

// CD-30: com um resolvedor e um registro falsos. Nenhuma consulta sai da máquina.

type dnsFalso struct {
	txt       map[string][]string
	semRede   map[string]bool
	consultas atomic.Int32
}

func (d *dnsFalso) responder(nome string) error {
	d.consultas.Add(1)
	if d.semRede[nome] {
		return &net.DNSError{Err: "sem resposta", Name: nome, IsTimeout: true}
	}
	return &net.DNSError{Err: "não existe", Name: nome, IsNotFound: true}
}

func (d *dnsFalso) LookupTXT(_ context.Context, nome string) ([]string, error) {
	if v, ok := d.txt[nome]; ok && !d.semRede[nome] {
		d.consultas.Add(1)
		return v, nil
	}
	return nil, d.responder(nome)
}

func (d *dnsFalso) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	d.consultas.Add(1)
	return []netip.Addr{netip.MustParseAddr("192.0.2.10")}, nil
}

func (d *dnsFalso) LookupMX(_ context.Context, nome string) ([]*net.MX, error) {
	d.consultas.Add(1)
	return []*net.MX{{Host: "mx.nitrous.test.", Pref: 10}}, nil
}

func (d *dnsFalso) LookupNS(_ context.Context, nome string) ([]*net.NS, error) {
	d.consultas.Add(1)
	return []*net.NS{{Host: "ns1.nitrous.test."}}, nil
}

type rdapFalso struct{ vence time.Time }

func (r rdapFalso) Do(req *http.Request) (*http.Response, error) {
	corpo := `{"events":[{"eventAction":"expiration","eventDate":"` + r.vence.UTC().Format(time.RFC3339) + `"}]}`
	if req.URL.Host != "rdap.verisign.com" {
		corpo = `{}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(corpo)), Header: http.Header{}}, nil
}

func setupDominio(t *testing.T, ligado bool, dns *dnsFalso) (*harness, *client) {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.DNS, c.Console.Dominio, c.Console.DKIMSeletores = ligado, "exemplo-nitrous.com", []string{"um", "dois"}
	})
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas`); err != nil {
		t.Fatal(err)
	}
	h.app.Plataforma.ComDNS(dns).ComHTTP(rdapFalso{vence: h.app.Plataforma.Now().Add(10*24*time.Hour + time.Hour)})
	return h, donoComDuasEtapas(t, h)
}

func TestDominioDesligadoNaoConsultaNada(t *testing.T) {
	dns := &dnsFalso{}
	h, dono := setupDominio(t, false, dns)
	outro, _ := h.empresa("Empresa Comum Dominio")
	expect(t, outro.do("GET", "/v1/plataforma/dominio", nil), 404)

	if err := h.app.Plataforma.VerificarDominio(context.Background()); err != nil {
		t.Fatal(err)
	}
	var d plataforma.DominioConsole
	r := dono.do("GET", "/v1/plataforma/dominio", nil)
	expect(t, r, 200)
	r.JSON(&d)
	if d.Ativo || len(d.Falta) != 1 || d.Falta[0] != "NITROUS_CONSOLE_DNS" || len(d.Email) != 0 || len(d.Registros) != 0 || d.Registro != nil || d.VerificadoEm != nil {
		t.Fatalf("%+v", d)
	}
	if n := dns.consultas.Load(); n != 0 {
		t.Fatalf("desligado, consultou %d vezes", n)
	}
}

func TestDominioSituacoesCacheEAlertas(t *testing.T) {
	dns := &dnsFalso{
		txt: map[string][]string{
			"exemplo-nitrous.com":                 {"outra coisa", "v=spf1 include:envio.test +all"},
			"dois._domainkey.exemplo-nitrous.com": {"k=rsa; p=MIGfMA0GCSq"},
		},
		semRede: map[string]bool{"_dmarc.exemplo-nitrous.com": true},
	}
	h, dono := setupDominio(t, true, dns)
	var d plataforma.DominioConsole
	dono.do("GET", "/v1/plataforma/dominio", nil).JSON(&d)
	sit := map[string]string{}
	for _, e := range d.Email {
		sit[e.Chave] = e.Situacao
	}
	// o que não respondeu fica «sem informação»: nem correto, nem ausente
	if sit["spf"] != "atencao" || sit["dkim"] != "ok" || sit["dmarc"] != "sem_informacao" {
		t.Fatalf("e-mail: %v", sit)
	}
	if d.Registro == nil || d.Registro.Dias == nil || *d.Registro.Dias != 10 || d.Registro.Situacao != "atencao" {
		t.Fatalf("registro: %+v", d.Registro)
	}
	if len(d.Registros) < 3 || d.Registros[0].Valores[0] != "192.0.2.10" {
		t.Fatalf("registros: %+v", d.Registros)
	}
	feitas := dns.consultas.Load()
	dono.do("GET", "/v1/plataforma/dominio", nil)
	if dns.consultas.Load() != feitas {
		t.Fatal("dentro de uma hora, a conferência é reaproveitada")
	}

	var visao plataforma.VisaoGeral
	dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&visao)
	titulos := ""
	for _, a := range visao.Alertas {
		if a.Area == "dominio" {
			titulos += a.Titulo + "; "
		}
	}
	if !strings.Contains(titulos, "SPF do domínio de e-mail exige revisão") || !strings.Contains(titulos, "Registro do domínio próximo do vencimento") || strings.Contains(titulos, "DMARC") {
		t.Fatalf("alertas: %s", titulos)
	}

	// corrigido o SPF e sem resposta do DNS depois: o alerta sai só com a confirmação
	s := h.app.Plataforma
	base := s.Now
	t.Cleanup(func() { s.Now = base })
	avancar := func(horas int) {
		s.Now = func() time.Time { return base().Add(time.Duration(horas) * time.Hour) }
		if err := s.VerificarDominio(context.Background()); err != nil {
			t.Fatal(err)
		}
		s.Now = base
	}
	temSPF := func() bool {
		dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&visao)
		for _, a := range visao.Alertas {
			if a.Area == "dominio" && strings.HasPrefix(a.Titulo, "SPF") {
				return true
			}
		}
		return false
	}
	dns.semRede["exemplo-nitrous.com"] = true
	avancar(2)
	if !temSPF() {
		t.Fatal("sem resposta não resolve o alerta")
	}
	delete(dns.semRede, "exemplo-nitrous.com")
	dns.txt["exemplo-nitrous.com"] = []string{"v=spf1 include:envio.test -all"}
	avancar(4)
	if temSPF() {
		t.Fatal("o SPF corrigido encerra o alerta")
	}
}
