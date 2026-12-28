package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/whatsapp"
)

// CD-19: página pública de status. Desligada por padrão; o público só vê estado por componente e o texto que o dono escreveu.

func setupStatus(t *testing.T) (*harness, *client) {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) { consoleCfg(c); c.WhatsAppInstancia, c.WhatsAppProvedor = "nitrous", "simulado" })
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM plataforma_config WHERE chave = 'status_pagina'`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_whatsapp_estado`); err != nil {
		t.Fatal(err)
	}
	return h, donoComDuasEtapas(t, h)
}

// chavesDe devolve, em ordem, todas as chaves de objeto da resposta (o contrato público, campo a campo).
func chavesDe(t *testing.T, b []byte) []string {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	achadas := map[string]bool{}
	var andar func(string, any)
	andar = func(pre string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, f := range x {
				if k == "$schema" {
					continue
				}
				achadas[pre+k] = true
				andar(pre+k+".", f)
			}
		case []any:
			for _, f := range x {
				andar(pre, f)
			}
		}
	}
	andar("", v)
	out := []string{}
	for k := range achadas {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func componentes(t *testing.T, r resp) map[string]string {
	t.Helper()
	var s plataforma.StatusPublico
	r.JSON(&s)
	out := map[string]string{}
	for _, c := range s.Componentes {
		out[c.ID] = c.Estado
	}
	return out
}

func TestStatusPublicoDesligadoPorPadraoESoDoDono(t *testing.T) {
	h, dono := setupStatus(t)
	outro, _ := h.empresa("Empresa Comum Status")
	ctx := context.Background()

	// antes da primeira verificação não há o que dizer: 503, nunca «operacional»
	expect(t, h.anon().do("GET", "/v1/publico/status", nil), 503)
	if err := h.app.Plataforma.VerificarStatus(ctx); err != nil {
		t.Fatal(err)
	}
	expect(t, h.anon().do("GET", "/v1/publico/status", nil), 404)

	// escrever é só do dono: sem login 401, usuário comum 404
	corpos := map[string][2]any{
		"/v1/plataforma/status/publicacao":                                                   {"PUT", map[string]any{"publicada": true, "motivo": "tentando publicar sem ser dono"}},
		"/v1/plataforma/status/incidentes":                                                   {"POST", map[string]any{"tipo": "incidente", "titulo": "Falso aviso", "texto": "não deveria entrar", "componentes": []string{"sistema"}, "motivo": "tentando escrever sem ser dono"}},
		"/v1/plataforma/status/incidentes/00000000-0000-0000-0000-000000000001/atualizacoes": {"POST", map[string]any{"texto": "não deveria", "motivo": "tentando escrever sem ser dono"}},
		"/v1/plataforma/status/incidentes/00000000-0000-0000-0000-000000000001/apagar":       {"POST", map[string]any{"motivo": "tentando apagar sem ser dono"}},
	}
	for rota, c := range corpos {
		expect(t, h.anon().do(c[0].(string), rota, c[1]), 401)
		expect(t, outro.do(c[0].(string), rota, c[1]), 404)
	}
	expect(t, outro.do("GET", "/v1/plataforma/status", nil), 404)
	expect(t, h.anon().do("GET", "/v1/publico/status", nil), 404)

	// o dono precisa de motivo
	expect(t, dono.do("PUT", "/v1/plataforma/status/publicacao", map[string]any{"publicada": true, "motivo": "curto"}), 422)
	r := dono.do("PUT", "/v1/plataforma/status/publicacao", map[string]any{"publicada": true, "motivo": "abrindo a página ao público"})
	expect(t, r, 200)
	if r.M()["publicada"] != true || !strings.HasSuffix(r.M()["link"].(string), "/status") {
		t.Fatalf("console: %s", r.Body)
	}
	r = h.anon().do("GET", "/v1/publico/status", nil)
	expect(t, r, 200)
	if cc := r.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control: %q", cc)
	}

	expect(t, dono.do("PUT", "/v1/plataforma/status/publicacao", map[string]any{"publicada": false, "motivo": "fechando a página de novo"}), 200)
	expect(t, h.anon().do("GET", "/v1/publico/status", nil), 404)
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_auditoria WHERE acao IN ('status.publicar', 'status.despublicar') AND motivo <> ''`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("auditoria: %d %v", n, err)
	}
}

func TestStatusPublicoSoEstadoETextoDoDono(t *testing.T) {
	h, dono := setupStatus(t)
	h.empresa("EmpresaSecretaStatus")
	ctx := context.Background()
	s := h.app.Plataforma
	expect(t, dono.do("PUT", "/v1/plataforma/status/publicacao", map[string]any{"publicada": true, "motivo": "abrindo a página ao público"}), 200)
	if err := s.VerificarStatus(ctx); err != nil {
		t.Fatal(err)
	}
	r := h.anon().do("GET", "/v1/publico/status", nil)
	expect(t, r, 200)
	if c := componentes(t, r); c["sistema"] != "operacional" || c["banco"] != "operacional" || c["whatsapp"] != "" {
		t.Fatalf("sem número de WhatsApp conectado o componente não aparece: %v", c)
	}

	// WhatsApp da plataforma: aparece depois de conectar; a queda só com a segunda rodada, perguntando à Evolution
	s.Sincrono = true
	s.RegistrarConexao(ctx, "nitrous", "open")
	if err := s.VerificarStatus(ctx); err != nil {
		t.Fatal(err)
	}
	if c := componentes(t, h.anon().do("GET", "/v1/publico/status", nil)); c["whatsapp"] != "operacional" {
		t.Fatalf("conectado: %v", c)
	}
	// o registro do webhook continua «open», mas o número caiu
	h.app.WhatsApp.DefinirConectado(false)
	for _, quer := range []string{"sem_informacao", "fora"} {
		antes := s.Now
		s.Now = func() time.Time { return antes().Add(30 * time.Second) } // rodadas seguidas precisam de intervalo
		if err := s.VerificarStatus(ctx); err != nil {
			t.Fatal(err)
		}
		if c := componentes(t, h.anon().do("GET", "/v1/publico/status", nil)); c["whatsapp"] != quer {
			t.Fatalf("queda do WhatsApp: %v, esperado %s", c, quer)
		}
	}

	// incidente do dono piora o componente; manutenção vale sobre o resto; a marcada para depois não muda nada ainda
	r = dono.do("POST", "/v1/plataforma/status/incidentes", map[string]any{"tipo": "incidente", "impacto": "degradado", "titulo": "Lentidão no sistema", "texto": "Estamos verificando.", "componentes": []string{"sistema"}, "motivo": "avisando os clientes"})
	expect(t, r, 201)
	var con plataforma.StatusConsole
	r.JSON(&con)
	id := con.Incidentes[0].ID.String()
	depois := diaRelogio(2) + "T10:00"
	expect(t, dono.do("POST", "/v1/plataforma/status/incidentes", map[string]any{"tipo": "manutencao", "titulo": "Manutenção programada", "texto": "Troca de servidor.", "componentes": []string{"banco"}, "inicio": depois, "motivo": "avisando com antecedência"}), 201)
	r = h.anon().do("GET", "/v1/publico/status", nil)
	expect(t, r, 200)
	if c := componentes(t, r); c["sistema"] != "degradado" || c["banco"] != "operacional" {
		t.Fatalf("incidente e manutenção futura: %v", c)
	}
	quer := []string{"componentes", "componentes.estado", "componentes.id", "componentes.nome", "incidentes", "incidentes.atualizacoes", "incidentes.atualizacoes.em",
		"incidentes.atualizacoes.texto", "incidentes.componentes", "incidentes.impacto", "incidentes.inicio", "incidentes.tipo", "incidentes.titulo", "verificado_em"}
	if got := chavesDe(t, r.Body); !slices.Equal(got, quer) {
		t.Fatalf("o público ganhou ou perdeu campo: %v", got)
	}
	// nada de empresa, e-mail do dono, motivo interno, versão ou identificador
	for _, proibido := range []string{"EmpresaSecretaStatus", emailDono, "avisando os clientes", "versao", "host", id, `"nitrous"`} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("vazou %q: %s", proibido, r.Body)
		}
	}

	expect(t, dono.do("POST", "/v1/plataforma/status/incidentes/"+id+"/atualizacoes", map[string]any{"texto": "Normalizado.", "encerrar": true, "motivo": "problema resolvido"}), 200)
	expect(t, dono.do("POST", "/v1/plataforma/status/incidentes/"+id+"/atualizacoes", map[string]any{"texto": "De novo.", "motivo": "problema resolvido"}), 409)
	r = h.anon().do("GET", "/v1/publico/status", nil)
	if c := componentes(t, r); c["sistema"] != "operacional" {
		t.Fatalf("depois de encerrar: %v", c)
	}
	if !strings.Contains(string(r.Body), "Normalizado.") || !strings.Contains(string(r.Body), `"fim"`) {
		t.Fatalf("o histórico fica: %s", r.Body)
	}
	// o encerrado há mais de 90 dias sai do público
	agora := s.Now
	s.Now = func() time.Time { return agora().Add(91 * 24 * time.Hour) }
	r = h.anon().do("GET", "/v1/publico/status", nil)
	if strings.Contains(string(r.Body), "Lentidão no sistema") {
		t.Fatalf("histórico velho continua: %s", r.Body)
	}
	// medição velha nunca vira «operacional»: componentes vazios, com a data da última verificação
	s.Now = func() time.Time { return agora().Add(plataforma.StatusValidade + time.Minute) }
	r = h.anon().do("GET", "/v1/publico/status", nil)
	expect(t, r, 200)
	if c := componentes(t, r); len(c) != 0 || r.M()["verificado_em"] == nil {
		t.Fatalf("medição velha: %s", r.Body)
	}
	s.Now = agora

	expect(t, dono.do("POST", "/v1/plataforma/status/incidentes/"+id+"/apagar", map[string]any{"motivo": "lançado por engano"}), 200)
	r = h.anon().do("GET", "/v1/publico/status", nil)
	if strings.Contains(string(r.Body), "Lentidão no sistema") {
		t.Fatalf("apagado continua: %s", r.Body)
	}
	// os vencimentos do console não levam o documento público para a auditoria
	expect(t, dono.do("PUT", "/v1/plataforma/vencimentos", map[string]any{"vps_vence_em": "2030-01-10", "motivo": "conferindo a auditoria"}), 200)
	var dados string
	if err := h.db.Sys.QueryRow(ctx, `SELECT dados::text FROM plataforma_auditoria WHERE acao = 'config.vencimentos' ORDER BY ocorrido_em DESC LIMIT 1`).Scan(&dados); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dados, "status_pagina") {
		t.Fatalf("auditoria inchada: %s", dados)
	}
}

// Dez gravações ao mesmo tempo, a primeira criando a linha: nenhuma se perde.
func TestStatusGravacoesSimultaneas(t *testing.T) {
	h, dono := setupStatus(t)
	expect(t, dono.do("GET", "/v1/plataforma/eu", nil), 200)
	feito := make(chan int, 10)
	for range 10 {
		go func() {
			r := dono.do("POST", "/v1/plataforma/status/incidentes", map[string]any{"tipo": "incidente", "titulo": "Aviso simultâneo", "texto": "teste de concorrência", "componentes": []string{"sistema"}, "motivo": "concorrência na gravação"})
			feito <- r.Status
		}()
	}
	for range 10 {
		if st := <-feito; st != 201 {
			t.Fatalf("status %d", st)
		}
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT jsonb_array_length(valor::jsonb->'incidentes') FROM plataforma_config WHERE chave = 'status_pagina'`).Scan(&n); err != nil || n != 10 {
		t.Fatalf("incidentes: %d %v", n, err)
	}
}

// waTravado segura a consulta até o teste soltar: é a rodada «em voo».
type waTravado struct {
	whatsapp.Provedor
	entrou, solta chan struct{}
	consultas     atomic.Int32
}

func (w *waTravado) Estado(context.Context) (whatsapp.Estado, error) {
	w.consultas.Add(1)
	w.entrou <- struct{}{}
	<-w.solta
	return whatsapp.Estado{Conectado: true, Situacao: "conectado"}, nil
}

// Página desligada não mede; e o que o dono grava durante uma rodada vale sobre o que ela tinha lido.
func TestStatusRodadaRespeitaOQueODonoGravou(t *testing.T) {
	h, dono := setupStatus(t)
	ctx := context.Background()
	s := h.app.Plataforma
	s.Sincrono = true
	s.RegistrarConexao(ctx, "nitrous", "open")
	wa := &waTravado{entrou: make(chan struct{}, 4), solta: make(chan struct{})}
	s.ComProvedorWhatsApp(wa)
	if err := s.VerificarStatus(ctx); err != nil {
		t.Fatal(err)
	}
	if wa.consultas.Load() != 0 {
		t.Fatal("página desligada consultou o WhatsApp")
	}

	publicou := make(chan int, 1)
	go func() {
		publicou <- dono.do("PUT", "/v1/plataforma/status/publicacao", map[string]any{"publicada": true, "motivo": "abrindo a página ao público"}).Status
	}()
	<-wa.entrou // a rodada da publicação já leu o documento e está medindo
	// o dono retira a página antes de a rodada terminar
	expect(t, dono.do("PUT", "/v1/plataforma/status/publicacao", map[string]any{"publicada": false, "motivo": "fechando a página de novo"}), 200)
	close(wa.solta)
	if st := <-publicou; st != 200 {
		t.Fatalf("publicar: %d", st)
	}
	expect(t, h.anon().do("GET", "/v1/publico/status", nil), 404)
}
