package app_test

import (
	"net/http"
	"slices"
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
	hoje := relogioFixo(t)
	// empresas gravadas direto: sem pessoas e sem atividade, as datas são relativas a agora
	nova := func(nome, situacao string, idade int, testeEmDias *int) string {
		id := uuid.New()
		var ate *time.Time
		if testeEmDias != nil {
			x := hoje.AddDate(0, 0, *testeEmDias)
			ate = &x
		}
		execSys(t, h, `INSERT INTO tenants (id, nome, situacao, plano, teste_ate, created_at) VALUES ($1, $2, $3, 'essencial', $4, $5)`,
			id, nome, situacao, ate, hoje.AddDate(0, 0, -idade))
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
	// mais de 28 dias sem atividade e sem acesso: parada (−40) e sem acesso (−20)
	if a := lista[1]; a.Nota != 40 || a.Faixa != "atencao" {
		t.Fatalf("empresa antiga sem acesso: %+v", a)
	}
	if r := saudeDe(t, dono, "filtro=risco&q=zzsaude"); len(r) != 1 {
		t.Fatalf("em risco: %+v", r)
	}
	if r := saudeDe(t, dono, "q=zzsaude"); len(r) != 2 || r[0].Empresa != "Zzsaude Parada" || r[1].Empresa != "Zzsaude Antiga" {
		t.Fatalf("contatos de hoje: %+v", r)
	}

	url := "/v1/plataforma/clientes/" + emRisco + "/contatos"
	amanha := br.DataEm(hoje.AddDate(0, 0, 1))
	expect(t, dono.do("POST", url, map[string]any{"resumo": "curto"}), 422)
	expect(t, dono.do("POST", url, map[string]any{"resumo": "Ligação sem resposta.", "proximo_contato": br.DataEm(hoje.AddDate(0, 0, -1))}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/clientes/"+uuid.NewString()+"/contatos", map[string]any{"resumo": "Ligação sem resposta."}), 404)
	envio := map[string]any{"id": uuid.NewString(), "resumo": "Ligação sem resposta.", "proximo_contato": amanha}
	expect(t, dono.do("POST", url, envio), http.StatusCreated)
	expect(t, dono.do("POST", url, envio), http.StatusCreated)
	// N6: o mesmo identificador com texto ou data diferente não é repetição: recusa em vez de descartar a edição
	expect(t, dono.do("POST", url, map[string]any{"id": envio["id"], "resumo": "Ligação atendida pelo gerente.", "proximo_contato": amanha}), http.StatusConflict)
	expect(t, dono.do("POST", url, map[string]any{"id": envio["id"], "resumo": envio["resumo"]}), http.StatusConflict)
	r := dono.do("GET", url, nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(1) || !strings.Contains(string(r.Body), "Ligação sem resposta.") {
		t.Fatalf("o mesmo envio grava uma vez: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'cliente.contato' AND empresa_id = '`+emRisco+`'`); n != 1 {
		t.Fatalf("o contato vai para a auditoria uma vez: %d", n)
	}
	if x := saudeDe(t, dono, "q=zzsaude"); len(x) != 1 || x[0].Empresa != "Zzsaude Antiga" {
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

// N1 a N4 e N10: cada sinal lido do banco chega à nota, e some quando deixa de valer.
func TestPlataformaSaudeSinaisDoBanco(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	_, email := h.empresa("Zzsinais Comércio")
	id := tenantDe(t, h, email)
	execSys(t, h, `INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada)
		SELECT tenant_id, id, 'LOJA TESTE LTDA', now() - interval '400 days', now() - interval '2 days', 'abc', '\x00', '\x00' FROM lojas WHERE tenant_id = $1`, id)
	execSys(t, h, `INSERT INTO msg_canais (id, tenant_id, tipo, provedor, ativo, desconectado_em) VALUES (gen_random_uuid(), $1, 'whatsapp', 'fake', true, now())`, id)
	execSys(t, h, `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, tipo_mensagem, destino, chave_idempotencia, estado)
		SELECT gen_random_uuid(), tenant_id, id, 'whatsapp', 'texto', '5500000000000', 'zzsinais', 'morta' FROM msg_canais WHERE tenant_id = $1`, id)
	execSys(t, h, `INSERT INTO plataforma_deteccoes (chave, item, nivel, titulo, empresa_id, primeiro_em) VALUES ('integracao|zzsinais', 'integracao', 'atencao', 'Integração parada', $1, now())`, id)
	execSys(t, h, `INSERT INTO suporte_chamados (id, tenant_id, user_id, autor_nome, autor_email, assunto)
		SELECT gen_random_uuid(), tenant_id, id, 'Pessoa', 'pessoa@nitrous.test', 'Assunto' FROM users WHERE tenant_id = $1 LIMIT 1`, id)

	const (
		semVenda    = "Sem primeira venda"
		certificado = "Certificado digital vencido"
		fila        = "Itens com erro nas filas"
	)
	ler := func() clienteDaSaude {
		t.Helper()
		l := saudeDe(t, dono, "filtro=todos&q=zzsinais")
		if len(l) != 1 {
			t.Fatalf("a empresa dos sinais: %+v", l)
		}
		return l[0]
	}
	tem := func(motivo string) bool { return slices.Contains(ler().Motivos, motivo) }
	for _, m := range []string{semVenda, certificado, "WhatsApp desconectado", "Chamado de suporte aguardando resposta", "Integração parada", fila} {
		if !tem(m) {
			t.Fatalf("faltou %q: %+v", m, ler())
		}
	}
	// N10: a busca não depende de acento
	if l := saudeDe(t, dono, "filtro=todos&q=zzsinais+comercio"); len(l) != 1 {
		t.Fatalf("busca sem acento: %+v", l)
	}

	// N1: a primeira venda vem da função da saúde, sem trazer os pedidos de todas as empresas
	execSys(t, h, `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, token)
		SELECT gen_random_uuid(), tenant_id, id, 'venda', 1, 'tok-zzsinais' FROM lojas WHERE tenant_id = $1 LIMIT 1`, id)
	if n := contar(t, h, `SELECT count(*) FROM app_console_saude(now()) WHERE tem_venda AND tenant_id = $1`, id); n != 1 {
		t.Fatalf("a função da saúde diz se há venda: %d", n)
	}
	if tem(semVenda) {
		t.Fatalf("com venda: %+v", ler())
	}
	execSys(t, h, `UPDATE pedidos SET deleted_at = now() WHERE tenant_id = $1`, id)
	if !tem(semVenda) {
		t.Fatalf("a venda excluída não conta: %+v", ler())
	}

	// N2: erro antigo nas filas não pesa para sempre
	execSys(t, h, `UPDATE msg_outbox SET atualizado_em = now() - interval '8 days' WHERE tenant_id = $1`, id)
	if tem(fila) {
		t.Fatalf("erro de 8 dias atrás: %+v", ler())
	}
	// N4: certificado de loja desativada não pesa
	execSys(t, h, `UPDATE lojas SET ativo = false WHERE tenant_id = $1`, id)
	if tem(certificado) {
		t.Fatalf("certificado de loja desativada: %+v", ler())
	}
}
