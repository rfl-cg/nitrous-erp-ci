package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mail"
)

// CAD-03: extrato do cliente e do fornecedor (JSON, PDF, CSV e e-mail), sem migration.

type linhaExtrato struct {
	Data, Tipo, Descricao, Debito, Credito, Informativo, Saldo string
	Numero                                                     *float64
}

type extratoResp struct {
	Papel, Nome, De, Ate string
	SaldoAnterior        string `json:"saldo_anterior"`
	TotalDebitos         string `json:"total_debitos"`
	TotalCreditos        string `json:"total_creditos"`
	SaldoFinal           string `json:"saldo_final"`
	Vencido              string
	Limite               *struct {
		Limite     *string
		EmUso      string `json:"em_uso"`
		Disponivel *string
	}
	Linhas []linhaExtrato
	Emails []string
	Nota   string
}

func getExtrato(t *testing.T, c *client, id, query string) extratoResp {
	t.Helper()
	r := c.do("GET", "/v1/pessoas/"+id+"/extrato?"+query, nil)
	expect(t, r, 200)
	var e extratoResp
	r.JSON(&e)
	return e
}

func amanha() string { return diaRelogio(1) }

func TestExtratoClienteOrdemSaldoEPeriodos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Extrato Cli")
	x := montarVendas(t, c)
	venda := vendaAPrazo(t, c, x, "2", "15,60", "15,60")
	cs := contasDaOrigem(t, c, "receber", "venda", venda)
	// baixa parcial de 5,00 na 1ª parcela
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[0]["id"].(string)+"/baixas", map[string]any{"data": "2026-11-20", "valor": "5,00"}), 200)
	// uma conta antiga e vencida (20,00)
	venda2 := vendaAPrazoCom(t, c, x, map[string]any{"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20,00"}}}, nil, "1", "20,00")
	c2 := contasDaOrigem(t, c, "receber", "venda", venda2)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET competencia = '2026-10-01', vencimento = '2026-10-20' WHERE id = $1`, c2[0]["id"]); err != nil {
		t.Fatal(err)
	}
	// devolução de 1 item em vale: abate a 2ª parcela (15,60) e gera o vale
	expect(t, devolverItem(c, venda, "1", "vale"), 201)
	// um vale avulso (sem devolução) aparece; o vale gerado pela devolução não repete a devolução
	if _, err := h.db.Sys.Exec(context.Background(), `WITH v AS (INSERT INTO vales_compra (id, tenant_id, codigo, cliente_id, valor_inicial, saldo, origem)
			SELECT gen_random_uuid(), tenant_id, 'AVULSO1', id, 7, 7, 'avulso' FROM pessoas WHERE id = $1 RETURNING id, tenant_id)
		INSERT INTO vale_movimentos (id, tenant_id, vale_id, tipo, valor, saldo_apos) SELECT gen_random_uuid(), tenant_id, id, 'credito', 7, 7 FROM v`, x.cliente); err != nil {
		t.Fatal(err)
	}

	e := getExtrato(t, c, x.cliente, "de=2026-11-01&ate="+amanha())
	if e.Papel != "cliente" || e.SaldoAnterior != "20.00" || e.TotalDebitos != "15.60" || e.TotalCreditos != "5.00" || e.SaldoFinal != "30.60" || e.Vencido != "20.00" {
		t.Fatalf("extrato: %+v", e)
	}
	var tipos []string
	for _, l := range e.Linhas {
		tipos = append(tipos, l.Tipo)
	}
	if strings.Join(tipos, ",") != "titulo,baixa,devolucao,vale" {
		t.Fatalf("ordem das linhas: %v (%+v)", tipos, e.Linhas)
	}
	if l := e.Linhas[0]; l.Data != "2026-11-08" || l.Debito != "15.60" || l.Saldo != "35.60" {
		t.Fatalf("título: %+v", l)
	}
	if l := e.Linhas[1]; l.Data != "2026-11-20" || l.Credito != "5.00" || l.Saldo != "30.60" {
		t.Fatalf("baixa: %+v", l)
	}
	if l := e.Linhas[2]; l.Informativo != "15.60" || l.Saldo != "30.60" {
		t.Fatalf("devolução informativa não mexe no saldo: %+v", l)
	}
	if l := e.Linhas[3]; !strings.Contains(l.Descricao, "AVULSO1") || l.Informativo != "7.00" {
		t.Fatalf("vale: %+v", l)
	}
	if len(e.Linhas) != 4 || e.Nota == "" || !strings.Contains(e.Nota, "devolução de venda ou de compra") {
		t.Fatalf("o vale da devolução não repete e a nota avisa dos valores atuais: %+v", e)
	}
	if e.Limite == nil {
		t.Fatal("cliente traz o limite")
	}

	// o saldo anterior do período seguinte bate com o saldo final do período anterior
	p1 := getExtrato(t, c, x.cliente, "de=2026-11-01&ate=2026-11-20")
	p2 := getExtrato(t, c, x.cliente, "de=2026-11-21&ate="+amanha())
	if p1.SaldoFinal != "30.60" || p2.SaldoAnterior != p1.SaldoFinal {
		t.Fatalf("encadeamento: %s -> %s", p1.SaldoFinal, p2.SaldoAnterior)
	}

	// M2: a devolução reduz a conta também no passado; o saldo de abertura depois dela já considera isso (30,60 e não 46,20)
	if ab := getExtrato(t, c, x.cliente, "de="+diaRelogio(0)+"&ate="+amanha()); ab.SaldoAnterior != "30.60" {
		t.Fatalf("saldo de abertura depois da devolução: %s", ab.SaldoAnterior)
	}

	// período inválido
	expect(t, c.do("GET", "/v1/pessoas/"+x.cliente+"/extrato?de=2026-12-01&ate=2026-11-01", nil), 422)
	expect(t, c.do("GET", "/v1/pessoas/"+x.cliente+"/extrato?de=ontem", nil), 422)

	// arquivos: CSV com ";" e PDF
	r := c.do("GET", "/v1/pessoas/"+x.cliente+"/extrato/arquivo?formato=csv&de=2026-11-01&ate="+amanha(), nil)
	expect(t, r, 200)
	if !strings.Contains(r.Header.Get("Content-Type"), "text/csv") || !strings.Contains(string(r.Body), "Data;Tipo;Conta nº;Descrição") || !strings.Contains(string(r.Body), "Saldo final") {
		t.Fatalf("csv: %s", r.Body)
	}
	r = c.do("GET", "/v1/pessoas/"+x.cliente+"/extrato/arquivo?formato=pdf&de=2026-11-01&ate="+amanha(), nil)
	expect(t, r, 200)
	if r.Header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(r.Body, []byte("%PDF")) {
		t.Fatalf("pdf: %q", r.Body[:20])
	}

	// outra empresa não enxerga o cadastro
	outra, _ := h.empresa("Extrato Outra")
	expect(t, outra.do("GET", "/v1/pessoas/"+x.cliente+"/extrato", nil), 404)

	// sem a permissão de ver o financeiro, sem valores
	so := usuarioComLojas(t, h, c, "Sem Fin", []string{"cadastros.clientes.ver"}, lojasDe(t, c))
	expect(t, so.do("GET", "/v1/pessoas/"+x.cliente+"/extrato", nil), 403)

	// MCP lê o mesmo service
	s := h.sessaoMCP(t, c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "extrato_pessoa", Arguments: map[string]any{"pessoa_id": x.cliente, "de": "2026-11-01", "ate": amanha()}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"saldo_final":"30.60"`) {
		t.Fatalf("extrato_pessoa: %v %+v", err, res)
	}
}

func TestExtratoFornecedorComprasEPagamentos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Extrato Forn")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Luz")
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "competencia": "2026-11-02", "valor": "300,00"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"data": "2026-11-10", "valor": "100,00"}), 200)

	e := getExtrato(t, c, forn, "de=2026-11-01&ate=2026-11-30")
	if e.Papel != "fornecedor" || e.SaldoAnterior != "0.00" || e.TotalDebitos != "300.00" || e.TotalCreditos != "100.00" || e.SaldoFinal != "200.00" || e.Limite != nil {
		t.Fatalf("fornecedor: %+v", e)
	}
	if len(e.Linhas) != 2 || e.Linhas[0].Tipo != "titulo" || e.Linhas[1].Tipo != "baixa" {
		t.Fatalf("linhas: %+v", e.Linhas)
	}
	// transportadora não tem extrato
	r = c.do("POST", "/v1/transportadoras", clientePJ("11444777000161", "Transporte Rápido"))
	expect(t, r, 201)
	expect(t, c.do("GET", "/v1/pessoas/"+r.M()["id"].(string)+"/extrato", nil), 422)
}

func TestExtratoClienteRestritoPorLoja(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Extrato Lojas")
	b := montarFin(t, x.admin)
	r := x.admin.do("POST", "/v1/clientes", clientePJ("11444777000161", "Cliente Duas Lojas"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-02", "valor": "100,00"})), 201)
	bB := b
	bB.conta = contaNaLoja(t, x.adminB, "Banco Loja B") // o lançamento só aceita conta disponível na loja ativa
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", bB.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-03", "valor": "70,00"})), 201)

	if e := getExtrato(t, x.admin, cli, "de=2026-11-01&ate=2026-11-30"); e.SaldoFinal != "170.00" {
		t.Fatalf("administrador vê as duas lojas: %+v", e)
	}
	if e := getExtrato(t, x.soA, cli, "de=2026-11-01&ate=2026-11-30"); e.SaldoFinal != "100.00" || len(e.Linhas) != 1 {
		t.Fatalf("quem só tem a loja A vê só ela: %+v", e)
	}
}

func TestExtratoBaixaComJurosDescontoEAntesDaCompetencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Extrato Baixa")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePJ("11444777000161", "Cliente Juros"))
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "competencia": "2026-11-10", "vencimento": "2026-11-10", "valor": "100,00"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// M3: baixa de 60,00 com juros 3,00 e multa 2,00 e desconto 4,00; M4: dada antes da competência da conta
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/baixas", map[string]any{"data": "2026-11-05", "valor": "60,00", "juros": "3,00", "multa": "2,00", "desconto": "4,00"}), 200)
	e := getExtrato(t, c, cli, "de=2026-11-01&ate=2026-11-30")
	if len(e.Linhas) != 2 || e.Linhas[0].Tipo != "baixa" || e.Linhas[1].Tipo != "titulo" {
		t.Fatalf("a baixa anterior à competência vem antes, em ordem de data: %+v", e.Linhas)
	}
	d := e.Linhas[0].Descricao
	if e.Linhas[0].Saldo != "-60.00" || e.Linhas[1].Saldo != "40.00" || e.SaldoFinal != "40.00" ||
		!strings.Contains(d, "60,00") || !strings.Contains(d, "juros/multa R$ 5,00") || !strings.Contains(d, "desconto R$ 4,00") {
		t.Fatalf("saldo corrente coerente e baixa com juros, multa e desconto: %+v", e.Linhas)
	}
}

func TestExtratoEnviaPorEmailSoParaCadastrado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Extrato Mail")
	x := montarVendas(t, c) // o cliente tem compras@serra.nitrous.test
	vendaAPrazo(t, c, x, "1", "15,60")
	mem := h.app.Mail.(*mail.Memoria)
	antes := len(mem.Todas())
	corpo := func(para string) map[string]any {
		m := map[string]any{"de": "2026-11-01", "ate": "2026-11-30"}
		if para != "" {
			m["para"] = para
		}
		return m
	}
	url := "/v1/pessoas/" + x.cliente + "/extrato/email"

	// H1: endereço qualquer é recusado, nada sai
	expect(t, c.do("POST", url, corpo("alguem@fora.nitrous.test")), 422)
	expect(t, c.do("POST", url, corpo("sem-arroba")), 422)
	if n := len(mem.Todas()); n != antes {
		t.Fatalf("e-mail saiu para endereço não cadastrado: %d", n-antes)
	}
	// o e-mail principal (vazio ou digitado, sem diferenciar maiúsculas) funciona
	r := c.do("POST", url, corpo(""))
	expect(t, r, 200)
	if r.M()["enviado"] != true || r.M()["para"] != "compras@serra.nitrous.test" {
		t.Fatalf("envio: %s", r.Body)
	}
	expect(t, c.do("POST", url, corpo("COMPRAS@serra.nitrous.test")), 200)
	todas := mem.Todas()
	if len(todas) != antes+2 {
		t.Fatalf("esperava 2 e-mails novos, vieram %d", len(todas)-antes)
	}
	m := todas[len(todas)-1]
	if !strings.EqualFold(m.Para, "compras@serra.nitrous.test") || len(m.Anexos) != 1 || m.Anexos[0].Tipo != "application/pdf" || !bytes.HasPrefix(m.Anexos[0].Dados, []byte("%PDF")) {
		t.Fatalf("e-mail: %+v", m)
	}
	// o cadastro lista os e-mails permitidos e registra o envio no histórico
	if e := getExtrato(t, c, x.cliente, ""); len(e.Emails) != 1 {
		t.Fatalf("e-mails do cadastro: %v", e.Emails)
	}
	if !strings.Contains(string(c.do("GET", "/v1/clientes/"+x.cliente+"/eventos", nil).Body), "extrato_enviado") {
		t.Fatal("o envio não ficou no histórico do cliente")
	}

	// quem só vê não envia (403), mas vê o extrato
	soVe := usuarioComLojas(t, h, c, "So Ve", []string{"cadastros.clientes.ver", "financeiro.receber.ver"}, lojasDe(t, c))
	expect(t, soVe.do("POST", url, corpo("")), 403)
	expect(t, soVe.do("GET", "/v1/pessoas/"+x.cliente+"/extrato", nil), 200)

	// limite de 5 por hora por cadastro (já foram 2)
	for i := 0; i < 3; i++ {
		expect(t, c.do("POST", url, corpo("")), 200)
	}
	expect(t, c.do("POST", url, corpo("")), 429)
}

// PERM-05: quem só vê o extrato (sem enviar) e tem escopo «proprio» recebe 404 num cliente de outra pessoa, igual a um id que não existe.
// O 403 de «não pode enviar» não pode vir antes do escopo: revelaria que o cadastro existe.
func TestExtratoClienteForaDoEscopoResponde404MesmoSemPermissaoDeEnviar(t *testing.T) {
	x := novoEscopoCenario(t, "Extrato Escopo")
	soVe, _ := usuarioNoGrupo(t, x.h, x.admin, "Esc SoVe", []string{"cadastros.clientes.ver", "financeiro.receber.ver"})
	var uSoVe uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE nome = 'Usuário Esc SoVe' AND tenant_id = $1`, x.tenant).Scan(&uSoVe); err != nil {
		t.Fatal(err)
	}
	x.ligar(t, "ativo", uSoVe, "proprio")

	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30"}
	inexistente := uuid.NewString()
	for _, caminho := range []string{"/extrato", "/extrato/arquivo?formato=csv"} {
		expect(t, soVe.do("GET", "/v1/pessoas/"+x.cliB+caminho, nil), 404)
		expect(t, soVe.do("GET", "/v1/pessoas/"+inexistente+caminho, nil), 404)
	}
	// o envio (que a pessoa não tem) também responde 404 no cliente de fora, e igual ao id que não existe
	foraDoEscopo := soVe.do("POST", "/v1/pessoas/"+x.cliB+"/extrato/email", corpo)
	semCadastro := soVe.do("POST", "/v1/pessoas/"+inexistente+"/extrato/email", corpo)
	expect(t, foraDoEscopo, 404)
	expect(t, semCadastro, 404)
}
