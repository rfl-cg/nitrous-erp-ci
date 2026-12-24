package plataforma

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/whatsapp"
)

// CD-19 sem banco: o pool aponta para uma porta fechada, que é o «banco fora do ar» de verdade.

type waFalso struct {
	estado    whatsapp.Estado
	err       error
	consultas int
}

func (w *waFalso) Nome() string                                              { return "falso" }
func (w *waFalso) Enviar(context.Context, whatsapp.Mensagem) (string, error) { return "", nil }
func (w *waFalso) Estado(context.Context) (whatsapp.Estado, error) {
	w.consultas++
	return w.estado, w.err
}

type dockerFalso struct {
	corpo    string
	chamadas int
}

func (d *dockerFalso) Do(*http.Request) (*http.Response, error) {
	d.chamadas++
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(d.corpo))}, nil
}

var conectado = whatsapp.Estado{Conectado: true, Situacao: "conectado"}

// passar adianta o relógio de cada serviço de teste.
var passar = map[*Service]func(time.Duration){}

// servicoSemBanco: página publicada na última leitura, número de WhatsApp já conhecido e banco inalcançável.
func servicoSemBanco(t *testing.T, cfg config.Console) (*Service, *waFalso) {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://ninguem:x@127.0.0.1:1/nada?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := NewService(&db.DB{App: pool, Sys: pool}, config.Config{Console: cfg}, nil, nil, "")
	wa := &waFalso{estado: conectado}
	s.ComProvedorWhatsApp(wa)
	s.status.carregada, s.status.doc.Publicada, s.status.temNumero = true, true, true
	relogio := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return relogio }
	passar[s] = func(d time.Duration) { relogio = relogio.Add(d) }
	t.Cleanup(func() { delete(passar, s) })
	return s, wa
}

func rodada(t *testing.T, s *Service) map[string]string {
	t.Helper()
	passar[s](statusIntervalo)
	if err := s.VerificarStatus(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, err := s.StatusPublico(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range p.Componentes {
		out[c.ID] = c.Estado
	}
	return out
}

func quer(t *testing.T, caso string, tem map[string]string, id, estado string) {
	t.Helper()
	if tem[id] != estado {
		t.Fatalf("%s: %s = %q, esperado %q (%v)", caso, id, tem[id], estado, tem)
	}
}

func TestStatusBancoForaSoNaSegundaRodada(t *testing.T) {
	s, _ := servicoSemBanco(t, config.Console{})
	c := rodada(t, s)
	quer(t, "primeira falha", c, compBanco, statusSemInfo)
	quer(t, "primeira falha", c, compSistema, statusOperacional)
	quer(t, "o WhatsApp foi confirmado na Evolution", c, compWhatsApp, statusOperacional)
	quer(t, "segunda falha", rodada(t, s), compBanco, statusFora)
}

func TestStatusWhatsAppNuncaOperacionalSemConfirmar(t *testing.T) {
	s, wa := servicoSemBanco(t, config.Console{})
	quer(t, "conectado", rodada(t, s), compWhatsApp, statusOperacional)
	wa.err = errors.New("Evolution não respondeu")
	quer(t, "erro na consulta", rodada(t, s), compWhatsApp, statusSemInfo)
	quer(t, "erro repetido", rodada(t, s), compWhatsApp, statusSemInfo)
	wa.err, wa.estado = nil, whatsapp.Estado{Situacao: "desconectado"}
	quer(t, "primeira desconexão", rodada(t, s), compWhatsApp, statusSemInfo)
	quer(t, "segunda desconexão", rodada(t, s), compWhatsApp, statusFora)
	wa.estado = conectado
	quer(t, "voltou", rodada(t, s), compWhatsApp, statusOperacional)
	wa.estado = whatsapp.Estado{Situacao: "conectando"}
	rodada(t, s)
	wa.estado = whatsapp.Estado{Situacao: "ausente"}
	quer(t, "conectando e depois ausente vale a menos grave", rodada(t, s), compWhatsApp, statusDegradado)
	s.ComProvedorWhatsApp(nil)
	if c := rodada(t, s); len(c) != 2 {
		t.Fatalf("sem provedor o WhatsApp não aparece: %v", c)
	}
}

func TestStatusConteineres(t *testing.T) {
	s, _ := servicoSemBanco(t, config.Console{DockerURL: "http://proxy"})
	d := &dockerFalso{corpo: `[{"Names":["/nitrous-evolution"],"State":"exited","Status":"Exited (1)"},{"Names":["/outro-postgres"],"State":"exited"}]`}
	s.ComHTTP(d)
	quer(t, "parado uma vez", rodada(t, s), compWhatsApp, statusSemInfo)
	quer(t, "parado duas vezes", rodada(t, s), compWhatsApp, statusFora)
	d.corpo = `[{"Names":["/nitrous-evolution"],"State":"running","Status":"Up 1 hour (unhealthy)"}]`
	rodada(t, s)
	quer(t, "doente", rodada(t, s), compWhatsApp, statusDegradado)
	d.corpo = `[{"Names":["/nitrous-evolution-1"],"State":"exited"}]`
	quer(t, "nome que não bate é ignorado", rodada(t, s), compWhatsApp, statusOperacional)
}

func TestStatusMemoriaEDiscoSemMexerNoColetor(t *testing.T) {
	dir := t.TempDir()
	escrever(t, dir, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 40 kB\n")
	s, _ := servicoSemBanco(t, config.Console{ProcDir: dir, DiscoPath: dir + "/nao-existe"})
	quer(t, "primeira rodada", rodada(t, s), compSistema, statusOperacional)
	quer(t, "segunda rodada", rodada(t, s), compSistema, statusDegradado)
	if s.col.prevCPUOk || !s.col.prevNetAt.IsZero() {
		t.Fatal("a verificação do status não pode gastar a leitura anterior do coletor do CD-03")
	}
	escrever(t, dir, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	quer(t, "folga de volta", rodada(t, s), compSistema, statusOperacional)
}

func TestStatusPaginaDesligadaNaoMede(t *testing.T) {
	s, wa := servicoSemBanco(t, config.Console{DockerURL: "http://proxy"})
	d := &dockerFalso{corpo: `[]`}
	s.ComHTTP(d)
	s.status.doc.Publicada = false
	if err := s.VerificarStatus(context.Background()); err != nil {
		t.Fatal(err)
	}
	if wa.consultas != 0 || d.chamadas != 0 || s.status.componentes != nil {
		t.Fatalf("página desligada mediu: whatsapp %d, docker %d, %v", wa.consultas, d.chamadas, s.status.componentes)
	}
}

// Duas rodadas coladas (publicação + periódica) não contam como seguidas.
func TestStatusRodadasColadasNaoConfirmam(t *testing.T) {
	s, _ := servicoSemBanco(t, config.Console{})
	rodada(t, s)
	passar[s](-statusIntervalo + 5*time.Second) // rodada() soma o intervalo: sobra 5 s
	quer(t, "5 s depois", rodada(t, s), compBanco, statusSemInfo)
	quer(t, "30 s depois", rodada(t, s), compBanco, statusFora)
}

type trafego struct {
	rota                    string
	status, falhas, pedidos int
	previsto                bool
}

func TestStatusErrosDaAPI(t *testing.T) {
	casos := []struct {
		nome     string
		trafego  []trafego
		minutos  int
		instavel bool
	}{
		{"espalhado em duas rotas", []trafego{{"a", 500, 5, 100, false}, {"b", 500, 5, 100, false}}, 2, true},
		{"um minuto só", []trafego{{"a", 500, 50, 50, false}}, 1, false},
		{"pouco movimento e tudo falhando", []trafego{{"a", 500, 2, 2, false}, {"b", 500, 2, 2, false}, {"c", 500, 1, 1, false}}, 2, true},
		{"uma rota crítica toda quebrada no meio do resto", []trafego{{"login", 500, 5, 5, false}, {"b", 200, 0, 500, false}}, 2, true},
		{"503 da conferência de sessão", []trafego{{"a", 503, 6, 6, false}}, 2, true},
		{"503 de propósito não conta", []trafego{{"a", 503, 50, 50, true}}, 2, false},
		{"rota de uma empresa com poucos erros", []trafego{{"integracao", 500, 4, 4, false}, {"b", 200, 0, 30, false}}, 2, false},
		{"menos da metade numa rota só", []trafego{{"a", 500, 40, 100, false}}, 2, false},
		{"abaixo de 5% espalhado", []trafego{{"a", 500, 5, 101, false}, {"b", 500, 5, 100, false}}, 2, false},
	}
	for _, c := range casos {
		m := NovoMedidor()
		for range c.minutos {
			for _, tr := range c.trafego {
				for i := range tr.pedidos {
					st := 200
					if i < tr.falhas {
						st = tr.status
					}
					m.registrar(tr.rota, st, time.Millisecond, tr.previsto)
				}
			}
			m.Fechar()
		}
		if got := m.Instavel(time.Now()); got != c.instavel {
			t.Errorf("%s: instável = %v", c.nome, got)
		}
		if m.Instavel(time.Now().Add(StatusValidade + 2*time.Minute)) {
			t.Errorf("%s: amostra velha (coletor parado) não conta", c.nome)
		}
	}
}

// O pânico conta como 500 e o 503 marcado chega marcado ao medidor.
func TestStatusMedidorContaPanicoEMarca(t *testing.T) {
	m := NovoMedidor()
	chamar := func(h http.HandlerFunc) {
		defer func() { _ = recover() }()
		m.Middleware(h).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/x", nil))
	}
	chamar(func(http.ResponseWriter, *http.Request) { panic("quebrou") })
	chamar(func(w http.ResponseWriter, r *http.Request) {
		httpapi.Err(r.Context(), apperr.IndisponivelPrevisto("sem configuração", time.Second))
		w.WriteHeader(503)
	})
	chamar(func(w http.ResponseWriter, r *http.Request) {
		httpapi.Err(r.Context(), apperr.Indisponivel("banco fora", time.Second))
		w.WriteHeader(503)
	})
	a := m.Agora()
	if a.Reqs != 3 || a.Erros5xx != 3 || m.janela.falhas != 2 {
		t.Fatalf("reqs %d, 5xx %d, falhas %d", a.Reqs, a.Erros5xx, m.janela.falhas)
	}
}

func TestStatusNaoTrocaDocumentoPorUmMaisVelhoEExpiraAMedicao(t *testing.T) {
	m := &memoriaStatus{}
	m.aplicar(documentoStatus{Revisao: 3})
	m.aplicar(documentoStatus{Revisao: 2, Publicada: true})
	if m.doc.Publicada || m.doc.Revisao != 3 {
		t.Fatalf("a rodada atrasada passou por cima do dono: %+v", m.doc)
	}
	agora := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	m.componentes, m.verificado = map[string]string{compSistema: statusOperacional}, agora
	if len(m.componentesAgora(agora.Add(StatusValidade))) != 1 || len(m.componentesAgora(agora.Add(StatusValidade+time.Second))) != 0 {
		t.Fatal("medição vencida não pode aparecer")
	}
}
