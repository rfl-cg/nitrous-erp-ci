package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/registro"
)

type consumidorOrigem struct {
	mu      sync.Mutex
	origens map[string]string // operacao_origem do contexto -> operação da própria entrega
}

func (c *consumidorOrigem) Nome() string { return "teste-registro" }

func (c *consumidorOrigem) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if registro.Origem(ctx) == e.OperacaoID {
		c.origens[registro.Origem(ctx)] = registro.IDOperacao(ctx)
	}
	return nil
}

// REG-01: o mesmo código na resposta, na linha do log, no que foi gravado e no consumidor do evento; pelo MCP também.
func TestOperacaoDaTelaAteAFila(t *testing.T) {
	logs := &logCapturado{}
	antes := slog.Default()
	slog.SetDefault(slog.New(registro.Novo(slog.NewJSONHandler(logs, nil))))
	t.Cleanup(func() { slog.SetDefault(antes) })
	h := setup(t)
	cons := &consumidorOrigem{origens: map[string]string{}}
	h.app.Eventos.Registrar(cons)
	c, email := h.empresa("Registro Unico")
	x := montarVendas(t, c)

	enviar := func(id string) string {
		corpo, _ := json.Marshal(map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "condicao": "sem", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		req, _ := http.NewRequest("POST", h.srv.URL+"/v1/vendas", bytes.NewReader(corpo))
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0)")
		req.Header.Set("X-Request-Id", id)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 201 {
			resposta, _ := io.ReadAll(res.Body)
			t.Fatalf("venda: %d %s", res.StatusCode, resposta)
		}
		return res.Header.Get("X-Request-Id")
	}
	const op = "reg01-op-da-tela"
	if got := enviar(op); got != op {
		t.Fatalf("resposta: %q", got)
	}
	// id inválido é trocado por um novo
	if got := enviar("tela <script>"); got == "" || strings.ContainsAny(got, " <") {
		t.Fatalf("id inválido devolvido: %q", got)
	}

	var linha map[string]any
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, op) && strings.Contains(l, `"msg":"http"`) {
			if err := json.Unmarshal([]byte(l), &linha); err != nil {
				t.Fatal(err)
			}
		}
	}
	tenant := tenantDe(t, h, email)
	for campo, quer := range map[string]any{"operacao": op, "tipo": "http", "area": "vendas", "acao": "POST /v1/vendas", "empresa": tenant.String(), "aparelho": "computador", "resultado": "ok", "canal": "api"} {
		if linha[campo] != quer {
			t.Errorf("linha http: %s = %v, queria %v (%v)", campo, linha[campo], quer, linha)
		}
	}
	for _, campo := range []string{"usuario", "loja", "duracao_ms"} {
		if linha[campo] == nil {
			t.Errorf("linha http sem %s: %v", campo, linha)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND operacao_id = $2`, tenant, op); n == 0 {
		t.Error("audit_log sem o código da operação")
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND operacao_id = $2`, tenant, op); n == 0 {
		t.Fatal("eventos sem o código da operação")
	}
	// O lote da rodada é pequeno e divide as entregas de todos os consumidores: roda até a desta venda sair, não um número fixo de vezes.
	var entrega string
	for n := range 50 {
		rodadas(t, h, 1)
		cons.mu.Lock()
		entrega = cons.origens[op]
		cons.mu.Unlock()
		if entrega != "" {
			t.Logf("entregue na rodada %d; entregas na fila: %d", n+1, contar(t, h, `SELECT count(*) FROM evento_entregas`))
			break
		}
	}
	if entrega == "" || entrega == op {
		t.Errorf("consumidor: origem %q sem operação própria (%q)", op, entrega)
	}

	// o login grava como nitrous_sys, coluna a coluna
	const logins = `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'sessao' AND acao = 'login' AND operacao_id IS NOT NULL`
	loginsAntes := contar(t, h, logins, tenant)
	expect(t, h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"}), 200)
	if n := contar(t, h, logins, tenant); n <= loginsAntes {
		t.Error("o registro do login ficou sem o código da operação")
	}

	// a entrega guarda o código dela, o mesmo que o consumidor viu: liga o que ele gravou à tela
	if n := contar(t, h, `SELECT count(*) FROM evento_entregas WHERE consumidor = 'teste-registro' AND operacao_id = $1`, entrega); n == 0 {
		t.Error("evento_entregas sem o código da entrega")
	}
	if s := logs.String(); !strings.Contains(s, "eventos: entrega concluída") || !strings.Contains(s, `"operacao_origem":"`+op+`"`) {
		t.Error("falta a linha da entrega com a origem")
	}

	chave, _ := h.chaveMCP(t, c, "Agente do registro", "mcp:read", "mcp:write")
	rt := &operacaoRT{base: bearerRT{chave}}
	cl := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil)
	s, err := cl.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: rt}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Conferir o registro", "prazo": diaRelogio(3)}})
	if err != nil || res.IsError {
		t.Fatalf("criar_tarefa: %v %s", err, textoMCP(res))
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND canal = 'mcp' AND operacao_id = $2`, tenant, rt.ultima()); n == 0 {
		t.Errorf("MCP: audit_log sem o código devolvido na resposta (%q)", rt.ultima())
	}
}

// operacaoRT guarda o X-Request-Id da última resposta.
type operacaoRT struct {
	base http.RoundTripper
	mu   sync.Mutex
	id   string
}

func (o *operacaoRT) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := o.base.RoundTrip(r)
	if err == nil {
		o.mu.Lock()
		o.id = res.Header.Get("X-Request-Id")
		o.mu.Unlock()
	}
	return res, err
}

func (o *operacaoRT) ultima() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.id
}
