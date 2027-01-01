package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
)

// CD-38: a lista por nota, o registro de contato com histórico e o acesso só do dono.

type clienteDaSaude struct {
	EmpresaID      string `json:"empresa_id"`
	Empresa        string
	Nota           int
	Faixa          string
	Motivos        []string
	ProximaAcao    string `json:"proxima_acao"`
	ProximoContato string `json:"proximo_contato"`
}

func saudeDe(t *testing.T, dono *client, consulta string) []clienteDaSaude {
	t.Helper()
	r := dono.do("GET", "/v1/plataforma/clientes/saude?"+consulta, nil)
	expect(t, r, 200)
	var out struct{ Items []clienteDaSaude }
	r.JSON(&out)
	return out.Items
}

func TestPlataformaSaudeDosClientesEContatos(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	// empresas gravadas direto: sem pessoas e sem atividade, as datas são relativas a agora
	nova := func(nome, situacao string, idade int, testeEmDias *int) string {
		id := uuid.New()
		var ate *time.Time
		if testeEmDias != nil {
			x := time.Now().AddDate(0, 0, *testeEmDias)
			ate = &x
		}
		execSys(t, h, `INSERT INTO tenants (id, nome, situacao, plano, teste_ate, created_at) VALUES ($1, $2, $3, 'essencial', $4, $5)`,
			id, nome, situacao, ate, time.Now().AddDate(0, 0, -idade))
		return id.String()
	}
	vencido := -3
	emRisco := nova("Zzsaude Parada", "teste", 100, &vencido)
	// 25 ações há 20 dias e nenhuma depois: uso parado
	execSys(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, ator_id, ator_nome, canal, created_at)
		SELECT gen_random_uuid(), $1, 'cliente', 'criado', 'usuario', $2, 'Pessoa', 'web', now() - interval '20 days' FROM generate_series(1, 25)`, emRisco, uuid.New())
	antiga := nova("Zzsaude Antiga", "ativa", 100, nil)
	nova("Zzsaude Suspensa", "suspensa", 100, nil)

	lista := saudeDe(t, dono, "filtro=todos&q=zzsaude")
	if len(lista) != 2 || lista[0].Empresa != "Zzsaude Parada" || lista[1].Empresa != "Zzsaude Antiga" {
		t.Fatalf("só empresas em teste ou ativas, a nota mais baixa primeiro: %+v", lista)
	}
	// parada: 100 − 40 (uso) − 20 (sem acesso) − 20 (sem venda) − 15 (teste encerrado)
	if p := lista[0]; p.Nota != 5 || p.Faixa != "risco" || p.ProximaAcao != "Ligação" || !strings.Contains(strings.Join(p.Motivos, "; "), "Sem acesso há 20 dias") {
		t.Fatalf("empresa parada: %+v", p)
	}
	if a := lista[1]; a.Nota != 80 || a.Faixa != "boa" {
		t.Fatalf("empresa antiga sem acesso: %+v", a)
	}
	if r := saudeDe(t, dono, "filtro=risco&q=zzsaude"); len(r) != 1 {
		t.Fatalf("em risco: %+v", r)
	}
	if r := saudeDe(t, dono, "q=zzsaude"); len(r) != 1 || r[0].Empresa != "Zzsaude Parada" {
		t.Fatalf("contatos de hoje: %+v", r)
	}

	url := "/v1/plataforma/clientes/" + emRisco + "/contatos"
	amanha := br.DataEm(time.Now().AddDate(0, 0, 1))
	expect(t, dono.do("POST", url, map[string]any{"resumo": "curto"}), 422)
	expect(t, dono.do("POST", url, map[string]any{"resumo": "Ligação sem resposta.", "proximo_contato": br.DataEm(time.Now().AddDate(0, 0, -1))}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/clientes/"+uuid.NewString()+"/contatos", map[string]any{"resumo": "Ligação sem resposta."}), 404)
	envio := map[string]any{"id": uuid.NewString(), "resumo": "Ligação sem resposta.", "proximo_contato": amanha}
	expect(t, dono.do("POST", url, envio), http.StatusCreated)
	expect(t, dono.do("POST", url, envio), http.StatusCreated)
	r := dono.do("GET", url, nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(1) || !strings.Contains(string(r.Body), "Ligação sem resposta.") {
		t.Fatalf("o mesmo envio grava uma vez: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'cliente.contato' AND empresa_id = '`+emRisco+`'`); n != 1 {
		t.Fatalf("o contato vai para a auditoria uma vez: %d", n)
	}
	if x := saudeDe(t, dono, "q=zzsaude"); len(x) != 0 {
		t.Fatalf("contato feito hoje e retorno amanhã: fora da lista do dia: %+v", x)
	}
	if x := saudeDe(t, dono, "filtro=todos&q=zzsaude+parada"); len(x) != 1 || x[0].ProximoContato != amanha {
		t.Fatalf("o retorno aparece na lista: %+v", x)
	}

	outro, _ := h.empresa("Empresa Comum Saude")
	expect(t, h.anon().do("GET", "/v1/plataforma/clientes/saude", nil), 401)
	expect(t, outro.do("GET", "/v1/plataforma/clientes/saude", nil), 404)
	expect(t, outro.do("GET", url, nil), 404)
	expect(t, outro.do("POST", url, map[string]any{"resumo": "tentando sem ser o dono"}), 404)

	expect(t, dono.do("POST", "/v1/plataforma/clientes/"+antiga+"/contatos", map[string]any{"resumo": "Conversa sobre o plano."}), http.StatusCreated)
	execSys(t, h, `DELETE FROM tenants WHERE id = $1`, antiga)
	if n := contar(t, h, `SELECT count(*) FROM plataforma_contatos WHERE empresa_id = '`+antiga+`'`); n != 0 {
		t.Fatalf("o histórico some com a empresa: %d", n)
	}
}
