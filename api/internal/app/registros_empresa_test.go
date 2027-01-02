package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// REG-05: o detalhe de um registro da própria empresa, com o antes e depois só pelo histórico do módulo.

type detalheReg struct {
	ID, Fonte, Detalhe, Rotulo, Usuario string
	Campos                              []struct {
		Campo         string
		Antes, Depois *string
	}
	CamposSemValor []string `json:"campos_sem_valor"`
	OutrosCampos   int      `json:"outros_campos"`
}

func lerDetalheReg(t *testing.T, c *client, fonte string, id uuid.UUID) (detalheReg, string) {
	t.Helper()
	r := c.do("GET", "/v1/registros/"+fonte+"/"+id.String(), nil)
	expect(t, r, 200)
	var d detalheReg
	r.JSON(&d)
	return d, string(r.Body)
}

// antesEDepois resume o antes e depois como "Campo: antes > depois", em ordem.
func antesEDepois(d detalheReg) string {
	v := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}
	var out []string
	for _, c := range d.Campos {
		out = append(out, c.Campo+": "+v(c.Antes)+" > "+v(c.Depois))
	}
	return strings.Join(out, "; ")
}

func eventoDe(t *testing.T, h *harness, entidade, objeto, acao string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM audit_log WHERE entidade = $1 AND entidade_id = $2 AND acao = $3 ORDER BY created_at DESC LIMIT 1`,
		entidade, objeto, acao).Scan(&id); err != nil {
		t.Fatalf("evento %s.%s de %s: %v", entidade, acao, objeto, err)
	}
	return id
}

// Cada uma das funções de histórico é alcançada: um registro de cada tipo de objeto, com o objeto de verdade, sai «disponível».
func TestRegistroDetalheDeCadaHistorico(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Registro Historicos")
	c := e.c
	ctx := context.Background()
	var tenant, loja uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT t.id, l.id FROM tenants t JOIN lojas l ON l.tenant_id = t.id WHERE t.nome = 'Registro Historicos' ORDER BY l.created_at, l.id LIMIT 1`).Scan(&tenant, &loja); err != nil {
		t.Fatal(err)
	}
	lojas := []map[string]any{{"loja_id": loja.String()}}
	produto := idCriado(t, c.do("POST", "/v1/produtos", map[string]any{"nome": "Produto Registro", "lojas": lojas}), 201)
	servico := idCriado(t, c.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço Registro", "valor_venda": "50", "lojas": lojas}), 201)
	fornecedor := idCriado(t, c.do("POST", "/v1/fornecedores", clientePJ("04221987000125", "Fornecedor Registro")), 201)
	transportadora := idCriado(t, c.do("POST", "/v1/transportadoras", map[string]any{"tipo_pessoa": "PJ", "nome": "Transportadora Registro"}), 201)
	funcionario := idCriado(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionário Registro", "lojas": []string{loja.String()}, "acesso": map[string]any{"permitir": false}}), 201)
	pedido := idCriado(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": e.cliente, "data": br.Hoje(), "itens": []map[string]any{{"item_id": servico, "quantidade": "1"}}}), 201)
	lanc := e.receber(t, nil)[0]
	e.gerar(t, lanc)
	var boleto, compra, notaServico string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM boletos WHERE lancamento_id = $1`, lanc).Scan(&boleto); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO compras (id, tenant_id, loja_id, tipo, numero, fornecedor_id, data_emissao, situacao_id, total)
		SELECT gen_random_uuid(), tenant_id, id, 'produto', 902, $2, '2026-03-10', (SELECT s.id FROM situacoes_compra s WHERE s.tenant_id = lojas.tenant_id LIMIT 1), 100
		FROM lojas WHERE id = $1 RETURNING id::text`, loja, fornecedor).Scan(&compra); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, token) VALUES (gen_random_uuid(), $1, $2, 97, 'tok-reg05') RETURNING id::text`, tenant, loja).Scan(&notaServico); err != nil {
		t.Fatal(err)
	}
	nota := inserirNotaFixa(t, h, notaFixa{loja: loja.String(), modelo: 55, numero: 302, status: "autorizada", emissao: "2026-03-10T15:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Um", total: "10.00"})

	objetos := map[string]string{"produto": produto, "servico": servico, "cliente": e.cliente, "fornecedor": fornecedor, "transportadora": transportadora,
		"funcionario": funcionario, "pedido": pedido, "compra": compra, "lancamento": lanc, "boleto": boleto, "nota_fiscal": nota, "nota_servico": notaServico}
	ligados := slices.Sorted(maps.Keys(h.app.MCPDeps.Registros.Historicos))
	if fmt.Sprint(ligados) != fmt.Sprint(slices.Sorted(maps.Keys(objetos))) {
		t.Fatalf("históricos ligados: %v", ligados)
	}
	for _, entidade := range ligados {
		obj := uuid.MustParse(objetos[entidade])
		id := gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: entidade, acao: "conferido", quando: emReg("09:00:00"), entidID: &obj})
		d, corpo := lerDetalheReg(t, c, "alteracoes", id)
		if d.Detalhe != "disponivel" || d.ID != id.String() {
			t.Errorf("%s: %s", entidade, corpo)
		}
		// o conteúdo gravado (nome, CPF, custo) não é um de/para: nada dele sai
		semSegredos(t, entidade, corpo)
	}
	id := gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "grupo_produto", acao: "atualizado", quando: emReg("09:00:00")})
	if d, corpo := lerDetalheReg(t, c, "alteracoes", id); d.Detalhe != "indisponivel" || len(d.Campos) != 0 {
		t.Fatalf("tipo sem histórico: %s", corpo)
	}
	// além dos 200 que a função do módulo entrega
	obj := uuid.MustParse(compra)
	velho := gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "compra", acao: "antigo", quando: emReg("01:00:00"), entidID: &obj})
	execReg(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, created_at)
		SELECT gen_random_uuid(), $1, 'compra', $2, 'teste', 'sistema', 'api', $3::timestamptz FROM generate_series(1, 200)`, tenant, compra, emReg("10:00:00"))
	if d, corpo := lerDetalheReg(t, c, "alteracoes", velho); d.Detalhe != "indisponivel" {
		t.Fatalf("além do teto do histórico: %s", corpo)
	}
}

func TestRegistroDetalheAntesEDepoisPermissoes(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Registro Detalhe")
	tenant := tenantDe(t, h, email)
	var loja string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	base := map[string]any{"nome": "Corte", "valor_venda": "10.00", "custo": "3.00", "lojas": []map[string]any{{"loja_id": loja}}}
	servico := idCriado(t, c.do("POST", "/v1/servicos", base), 201)
	base["valor_venda"], base["custo"] = "1250.50", "4.00"
	expect(t, c.do("PUT", "/v1/servicos/"+servico, base), 200)
	evServico := eventoDe(t, h, "servico", servico, "atualizado")

	pessoa := clientePJ("11444777000161", "Mercado Registro")
	pessoa["limite_credito"] = "500.00"
	cliente := idCriado(t, c.do("POST", "/v1/clientes", pessoa), 201)
	pessoa["limite_credito"] = "7000.00"
	expect(t, c.do("PUT", "/v1/clientes/"+cliente, pessoa), 200)
	evCliente := eventoDe(t, h, "cliente", cliente, "atualizado")

	d, corpo := lerDetalheReg(t, c, "alteracoes", evServico)
	if d.Detalhe != "disponivel" || antesEDepois(d) != "Custo: R$ 3,00 > R$ 4,00; Preço de venda: R$ 10,00 > R$ 1.250,50" || d.Usuario == "" {
		t.Fatalf("antes e depois do serviço: %s", corpo)
	}
	d, corpo = lerDetalheReg(t, c, "alteracoes", evCliente)
	if !strings.Contains(antesEDepois(d), "Limite de crédito: R$ 500,00 > R$ 7.000,00") {
		t.Fatalf("antes e depois do cliente: %s", corpo)
	}
	if strings.Contains(corpo, "limite_credito") || strings.Contains(corpo, `"dados"`) {
		t.Fatalf("chave guardada na resposta: %s", corpo)
	}

	perms := []string{"config.registros.ver", "itens.servicos.ver", "cadastros.clientes.ver"}
	semCusto, grupo := usuarioComPerms(t, h, c, "Sem Custo", "reg05-semcusto@nitrous.test", perms)
	expect(t, campos17(c, "grupo", grupo, map[string]string{"credito": "ocultar"}), 200)
	// a restrição de campos só vale com o modo ligado na empresa
	p22{h: h, admin: c, tenant: tenant}.modo(t, tudoAtivo17)
	d, corpo = lerDetalheReg(t, semCusto, "alteracoes", evServico)
	if antesEDepois(d) != "Preço de venda: R$ 10,00 > R$ 1.250,50" || strings.Contains(corpo, "3,00") || strings.Contains(corpo, "4,00") || strings.Contains(corpo, "Custo") {
		t.Fatalf("quem não vê custo: %s", corpo)
	}
	_, corpo = lerDetalheReg(t, semCusto, "alteracoes", evCliente)
	if strings.Contains(corpo, "500,00") || strings.Contains(corpo, "7.000,00") || strings.Contains(corpo, "Limite de crédito") {
		t.Fatalf("campo restrito apareceu: %s", corpo)
	}

	// sem a permissão do cadastro o registro aparece, o antes e depois não
	soCentral, _ := usuarioComPerms(t, h, c, "So Central", "reg05-central@nitrous.test", []string{"config.registros.ver"})
	d, corpo = lerDetalheReg(t, soCentral, "alteracoes", evServico)
	if d.Detalhe != "indisponivel" || len(d.Campos) != 0 || strings.Contains(corpo, "1.250") {
		t.Fatalf("sem permissão do módulo: %s", corpo)
	}
	expect(t, soCentral.do("GET", "/v1/registros", nil), 200)
	// config.seguranca lista, mas não abre o detalhe; sem nenhuma, nada
	seg, _ := usuarioComPerms(t, h, c, "So Seguranca", "reg05-seg@nitrous.test", []string{"config.seguranca", "itens.servicos.ver"})
	expect(t, seg.do("GET", "/v1/registros", nil), 200)
	expect(t, seg.do("GET", "/v1/registros/alteracoes/"+evServico.String(), nil), 403)
	nada, _ := usuarioComPerms(t, h, c, "Nada", "reg05-nada@nitrous.test", []string{"itens.servicos.ver"})
	expect(t, nada.do("GET", "/v1/registros", nil), 403)
	expect(t, nada.do("GET", "/v1/registros/alteracoes/"+evServico.String(), nil), 403)

	// acessos e integrações não têm antes e depois, e o motivo, o IP e o resumo gravados não saem
	gravarOutrasFontes(t, h, tenant, emReg("11:00:00"))
	p, _ := lerReg(t, c, "/v1/registros"+noDia)
	vistas := map[string]bool{}
	for _, i := range p.Items {
		if i.Fonte == "alteracoes" {
			continue
		}
		vistas[i.Fonte] = true
		d, corpo := lerDetalheReg(t, c, i.Fonte, uuid.MustParse(i.ID))
		if d.Detalhe != "nao_se_aplica" || d.Rotulo != i.Rotulo || len(d.Campos) != 0 {
			t.Fatalf("%s: %s", i.Fonte, corpo)
		}
		semSegredos(t, i.Fonte, corpo)
	}
	if len(vistas) != 4 {
		t.Fatalf("fontes conferidas: %v", vistas)
	}
	expect(t, c.do("GET", "/v1/registros/console/"+evServico.String(), nil), 422)
	expect(t, c.do("GET", "/v1/registros/acessos/"+evServico.String(), nil), 404)
}

func TestIsolamentoRegistroDetalheEmpresaELoja(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Registro Detalhe Lojas")
	outra, _ := h.empresa("Registro Detalhe Outra")
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	a, b := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	grava := func(loja *uuid.UUID) uuid.UUID {
		return gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "produto", acao: "atualizado", op: "op-reg05", quando: emReg("09:00:00"), loja: loja})
	}
	naA, naB, semLoja := grava(&a), grava(&b), grava(nil)
	expect(t, x.admin.do("GET", "/v1/registros/alteracoes/"+naB.String(), nil), 200)
	// outra empresa, com o id certo: não existe para ela
	expect(t, outra.do("GET", "/v1/registros/alteracoes/"+naA.String(), nil), 404)
	auditor := usuarioComLojas(t, h, x.admin, "Central A", []string{"config.registros.ver"}, []string{x.lojaA})
	lerDetalheReg(t, auditor, "alteracoes", naA)
	lerDetalheReg(t, auditor, "alteracoes", semLoja)
	expect(t, auditor.do("GET", "/v1/registros/alteracoes/"+naB.String(), nil), 404)

	// chave de API não leva a permissão, como na lista
	s := h.sessaoMCP(t, x.admin)
	if _, err := chamarMCP(s, "obter_registro", map[string]any{"fonte": "alteracoes", "id": naA.String()}); err == nil {
		t.Error("agente sem a permissão não deveria abrir o registro")
	}
	var tenantOutra uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Registro Detalhe Outra'`).Scan(&tenantOutra); err != nil {
		t.Fatal(err)
	}
	_, defs := mcpserver.Build(h.app.MCPDeps)
	rodou := 0
	for _, def := range defs {
		if def.Tool.Name != "obter_registro" {
			continue
		}
		for _, empresa := range []uuid.UUID{tenant, tenantOutra} {
			p := authctx.Principal{TenantID: empresa, UserID: uuid.New(), Tipo: "usuario", Canal: "mcp", Perms: []string{"config.registros.ver"}, TodasLojas: true}
			res, err := def.Run(authctx.With(context.Background(), p), json.RawMessage(`{"fonte":"alteracoes","id":"`+naA.String()+`"}`))
			if empresa == tenant {
				if err != nil {
					t.Fatal(err)
				}
				bruto, _ := json.Marshal(res)
				semSegredos(t, "mcp", string(bruto))
				if !strings.Contains(string(bruto), naA.String()) {
					t.Fatalf("mcp: %s", bruto)
				}
			} else if err == nil {
				t.Fatal("outra empresa abriu o registro pelo MCP")
			}
			rodou++
		}
	}
	if rodou != 2 {
		t.Fatal("ferramenta obter_registro ausente")
	}
}

// Venda, compra e cadastro gravam o de/para em formatos próprios: o detalhe mostra o valor, nunca diz que não há.
func TestRegistroDetalheVendaCompraEVendedor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Venda")
	x := montarVendas(t, c)
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "situacao_id": x.sitVen["Em aberto"],
		"itens": []map[string]any{{"item_id": x.servico, "quantidade": "1", "valor_unit": "100"}}}
	venda := idCriado(t, c.do("POST", "/v1/vendas", corpo), 201)
	corpo["itens"] = []map[string]any{{"item_id": x.servico, "quantidade": "1", "valor_unit": "80"}}
	expect(t, c.do("PUT", "/v1/vendas/"+venda, corpo), 200)
	conferir := func(c *client, entidade, objeto, acao, quer string) {
		t.Helper()
		d, bruto := lerDetalheReg(t, c, "alteracoes", eventoDe(t, h, entidade, objeto, acao))
		if d.Detalhe != "disponivel" || antesEDepois(d) != quer {
			t.Errorf("%s %s: %s", entidade, acao, bruto)
		}
	}
	conferir(c, "pedido", venda, "atualizado", "Total: R$ 100,00 > R$ 80,00")
	expect(t, c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	conferir(c, "pedido", venda, "situacao_alterada", "Situação: Em aberto > Cancelada")

	var vendedores []string
	for _, nome := range []string{"Ana Registro", "Bruno Registro"} {
		vendedores = append(vendedores, idCriado(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "lojas": []string{x.b.loja}, "acesso": map[string]any{"permitir": false}}), 201))
	}
	pessoa := clientePJ("11444777000161", "Mercado Vendedor")
	pessoa["vendedor_id"] = vendedores[0]
	cliente := idCriado(t, c.do("POST", "/v1/clientes", pessoa), 201)
	pessoa["vendedor_id"] = vendedores[1]
	expect(t, c.do("PUT", "/v1/clientes/"+cliente, pessoa), 200)
	d, bruto := lerDetalheReg(t, c, "alteracoes", eventoDe(t, h, "cliente", cliente, "atualizado"))
	if !strings.Contains(antesEDepois(d), "Vendedor: Ana Registro > Bruno Registro") {
		t.Errorf("vendedor: %s", bruto)
	}

	k := montarDevCompra(t, h, "Registro Compra")
	compra := k.comprar(t, k.emAberto)
	var sits []map[string]any
	k.c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+compra+"/situacao", map[string]any{"situacao_id": k.confirm}), 200)
	conferir(k.c, "compra", compra, "situacao_alterada", "Situação: "+sits[0]["nome"].(string)+" > "+sits[2]["nome"].(string))
}
