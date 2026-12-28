package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// CRM-G02: carteira e territórios (regiões, vendedor da região no cliente novo, «Transferir carteira» com oportunidades e meta).

func clienteSemVendedor(t *testing.T, c *client, nome string, end map[string]any) string {
	t.Helper()
	end["principal"] = true
	return novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "enderecos": []map[string]any{end}})
}

func vendedorDoCliente(t *testing.T, c *client, id string) any {
	t.Helper()
	r := c.do("GET", "/v1/clientes/"+id, nil)
	expect(t, r, 200)
	return r.M()["vendedor_id"]
}

func metaDe(t *testing.T, h *harness, vendedor string) string {
	t.Helper()
	var v *string
	err := h.db.Sys.QueryRow(context.Background(), `SELECT sum(valor)::text FROM metas_venda WHERE vendedor_id = $1 AND mes = date_trunc('month', $2::date)::date`, vendedor, diaRelogio(0)).Scan(&v)
	if err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func TestCarteiraRegiaoAtribuiVendedorAoClienteNovo(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Carteira Regioes")
	_, v2 := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Dois Carteira", []string{"rotas.visitar"}, []string{c.x.lojaA})
	adm := c.x.admin

	reg := func(corpo map[string]any) resp {
		return adm.do("POST", "/v1/carteira/regioes", corpo)
	}
	expect(t, reg(map[string]any{"nome": "Salvador", "tipo": "cidade", "uf": "ba", "cidade": "Salvador", "vendedor_id": c.vendID}), 201)
	barra := reg(map[string]any{"nome": "Barra", "tipo": "bairro", "uf": "BA", "cidade": "Salvador", "bairro": "Barra", "vendedor_id": v2})
	expect(t, barra, 201)
	expect(t, reg(map[string]any{"nome": "Litoral", "tipo": "cep", "cep_inicio": "42700-000", "cep_fim": "42799999", "vendedor_id": v2, "supervisor_id": c.vendID}), 201)

	// validação: nome repetido, faixa invertida, vendedor de outra empresa ou inexistente
	expect(t, reg(map[string]any{"nome": "salvador", "tipo": "cidade", "uf": "BA", "cidade": "Camaçari", "vendedor_id": v2}), 201) // nome só difere pela caixa: é outro nome
	expect(t, reg(map[string]any{"nome": "Barra", "tipo": "cidade", "uf": "BA", "cidade": "Camaçari", "vendedor_id": v2}), 422)
	expect(t, reg(map[string]any{"nome": "Faixa ruim", "tipo": "cep", "cep_inicio": "42799999", "cep_fim": "42700000", "vendedor_id": v2}), 422)
	expect(t, reg(map[string]any{"nome": "Sem dono", "tipo": "cidade", "uf": "BA", "cidade": "Ilhéus", "vendedor_id": uuid.NewString()}), 422)

	// cliente novo sem vendedor recebe o da região mais específica; com vendedor informado, vale o informado
	pituba := clienteSemVendedor(t, adm, "Cliente Pituba", map[string]any{"cidade": "SALVADOR", "uf": "BA", "bairro": "Pituba", "cep": "41810-000"})
	noBarra := clienteSemVendedor(t, adm, "Cliente Barra", map[string]any{"cidade": "Salvador", "uf": "BA", "bairro": "barra", "cep": "40140-000"})
	litoral := clienteSemVendedor(t, adm, "Cliente Litoral", map[string]any{"cidade": "Lauro de Freitas", "uf": "BA", "bairro": "Centro", "cep": "42.700-100"})
	recife := clienteSemVendedor(t, adm, "Cliente Recife", map[string]any{"cidade": "Recife", "uf": "PE", "bairro": "Boa Viagem", "cep": "51020-000"})
	if got := vendedorDoCliente(t, adm, pituba); got != c.vendID {
		t.Fatalf("Pituba deveria cair na região da cidade (vendedor 1): %v", got)
	}
	if got := vendedorDoCliente(t, adm, noBarra); got != v2 {
		t.Fatalf("Barra (bairro) vence a cidade: %v", got)
	}
	if got := vendedorDoCliente(t, adm, litoral); got != v2 {
		t.Fatalf("a faixa de CEP deveria valer: %v", got)
	}
	if got := vendedorDoCliente(t, adm, recife); got != nil {
		t.Fatalf("sem região, fica sem vendedor: %v", got)
	}
	informado := novaPessoa(t, adm, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Informado", "vendedor_id": c.vendID,
		"enderecos": []map[string]any{{"principal": true, "cidade": "Salvador", "uf": "BA", "bairro": "Barra"}}})
	if got := vendedorDoCliente(t, adm, informado); got != c.vendID {
		t.Fatalf("o vendedor informado não pode ser trocado pela região: %v", got)
	}

	// a fila «sem vendedor» lista só quem ficou sem dono
	fila := adm.do("GET", "/v1/clientes?vendedor_id=sem", nil)
	expect(t, fila, 200)
	if fila.M()["total"] != float64(1) {
		t.Fatalf("fila sem vendedor: %s", fila.Body)
	}

	// editar e excluir região: o cliente já atribuído continua com o vendedor
	id := barra.M()["id"].(string)
	expect(t, adm.do("PUT", "/v1/carteira/regioes/"+id, map[string]any{"nome": "Barra", "tipo": "bairro", "uf": "BA", "cidade": "Salvador", "bairro": "Barra", "vendedor_id": v2, "ativa": false}), 200)
	desligada := clienteSemVendedor(t, adm, "Cliente Barra 2", map[string]any{"cidade": "Salvador", "uf": "BA", "bairro": "Barra"})
	if got := vendedorDoCliente(t, adm, desligada); got != c.vendID {
		t.Fatalf("região inativa não recebe cliente novo (cai na cidade): %v", got)
	}
	expect(t, adm.do("DELETE", "/v1/carteira/regioes/"+id, nil), 204)
	expect(t, adm.do("DELETE", "/v1/carteira/regioes/"+id, nil), 404)
	if got := vendedorDoCliente(t, adm, noBarra); got != v2 {
		t.Fatalf("excluir a região não muda quem já foi atribuído: %v", got)
	}
	lista := adm.do("GET", "/v1/carteira/regioes", nil)
	expect(t, lista, 200)
	if lista.M()["total"] != float64(3) {
		t.Fatalf("regiões: %s", lista.Body)
	}
}

func TestCarteiraTransferirLevaOportunidadeEMetaMasNaoAComissao(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Carteira Transferir")
	vend2, v2 := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Dois Transf", []string{"rotas.visitar", "cadastros.clientes.ver"}, []string{c.x.lojaA})
	adm := c.x.admin
	mes := diaRelogio(0)[:7]

	// uma oportunidade aberta e uma ganha do cliente 0; um pedido antigo do vendedor 1
	aberta := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Gôndola de café", "cliente_id": c.clientes[0], "valor": "1000"})
	expect(t, aberta, 201)
	ganho := etapaDe(t, c.vend, "Ganho")
	ped := c.venda(t, h, c.clientes[0], 8001, 3, "500.00")
	fechada := c.vend.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": "Já fechada", "cliente_id": c.clientes[0], "valor": "10"})
	expect(t, fechada, 201)
	expect(t, c.vend.do("POST", "/v1/crm-campo/oportunidades/"+fechada.M()["id"].(string)+"/mover", map[string]any{"etapa_id": ganho, "pedido_id": ped}), 200)
	criarMeta(t, adm, mes, c.x.lojaA, c.vendID, "3000")

	corpo := func(extra map[string]any) map[string]any {
		m := map[string]any{"de_vendedor_id": c.vendID, "para_vendedor_id": v2, "cliente_ids": []string{c.clientes[0]}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	// a prévia não grava nada: 1 cliente, 1 oportunidade aberta, 1/3 da meta
	pv := adm.do("POST", "/v1/carteira/transferir/previa", corpo(nil))
	expect(t, pv, 200)
	if pv.M()["clientes"] != float64(1) || pv.M()["oportunidades"] != float64(1) || pv.M()["meta_valor"] != "1000.00" {
		t.Fatalf("prévia: %s", pv.Body)
	}
	if vendedorDoCliente(t, adm, c.clientes[0]) != c.vendID || metaDe(t, h, c.vendID) != "3000.00" {
		t.Fatal("a prévia não pode mudar nada")
	}
	// mesmo vendedor nos dois lados e vendedor de outra empresa são recusados
	expect(t, adm.do("POST", "/v1/carteira/transferir/previa", corpo(map[string]any{"para_vendedor_id": c.vendID})), 422)
	expect(t, adm.do("POST", "/v1/carteira/transferir/previa", corpo(map[string]any{"para_vendedor_id": uuid.NewString()})), 422)

	chave := "lote-" + uuid.NewString()
	r := adm.do("POST", "/v1/carteira/transferir", corpo(map[string]any{"motivo": "Vendedor saiu de férias", "chave": chave}))
	expect(t, r, 200)
	lote := r.M()
	if lote["clientes"] != float64(1) || lote["oportunidades"] != float64(1) || lote["meta_valor"] != "1000.00" || lote["repetido"] != false || lote["para_nome"] == "" {
		t.Fatalf("lote: %s", r.Body)
	}
	if vendedorDoCliente(t, adm, c.clientes[0]) != v2 || vendedorDoCliente(t, adm, c.clientes[1]) != c.vendID {
		t.Fatal("só o cliente escolhido muda de vendedor")
	}
	// a oportunidade aberta foi junto; a ganha ficou
	if h.sysInt(t, `SELECT count(*) FROM crm_oportunidades WHERE id = $1 AND vendedor_id = $2`, aberta.M()["id"], v2) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM crm_oportunidades WHERE id = $1 AND vendedor_id = $2`, fechada.M()["id"], c.vendID) != 1 {
		t.Fatal("a oportunidade aberta passa e a ganha fica com quem fechou")
	}
	// a meta: 2/3 ficam, 1/3 passa
	if metaDe(t, h, c.vendID) != "2000.00" || metaDe(t, h, v2) != "1000.00" {
		t.Fatalf("meta: %s / %s", metaDe(t, h, c.vendID), metaDe(t, h, v2))
	}
	// o pedido antigo (e a comissão dele) continua do vendedor que vendeu
	if h.sysInt(t, `SELECT count(*) FROM pedidos WHERE id = $1 AND vendedor_id = $2`, ped, c.vendID) != 1 {
		t.Fatal("a comissão do pedido já feito fica com quem vendeu")
	}
	// repetir a mesma chave não move nada de novo
	r = adm.do("POST", "/v1/carteira/transferir", corpo(map[string]any{"chave": chave}))
	expect(t, r, 200)
	if r.M()["repetido"] != true || r.M()["id"] != lote["id"] || metaDe(t, h, v2) != "1000.00" {
		t.Fatalf("repetição: %s", r.Body)
	}
	// o histórico guarda o lote e o cliente movido; não há o que transferir de novo
	hist := adm.do("GET", "/v1/carteira/lotes", nil)
	expect(t, hist, 200)
	if hist.M()["total"] != float64(1) {
		t.Fatalf("histórico: %s", hist.Body)
	}
	mov := adm.do("GET", "/v1/carteira/lotes/"+lote["id"].(string)+"/clientes", nil)
	expect(t, mov, 200)
	if mov.M()["total"] != float64(1) || !strings.Contains(string(mov.Body), c.clientes[0]) {
		t.Fatalf("clientes do lote: %s", mov.Body)
	}
	expect(t, adm.do("POST", "/v1/carteira/transferir", corpo(nil)), 422) // o cliente já é do vendedor que recebe

	// o novo dono enxerga a oportunidade (é dele agora) e o histórico é imutável
	if r := vend2.do("GET", "/v1/crm-campo/oportunidades?situacao=abertas", nil); r.Status != 200 || r.M()["total"] != float64(1) {
		t.Fatalf("o novo vendedor deveria ver a oportunidade: %d %s", r.Status, r.Body)
	}
	if _, err := h.db.App.Exec(context.Background(), `UPDATE carteira_movimentos SET motivo = 'x'`); err == nil {
		t.Fatal("o histórico da carteira é só de inclusão")
	}
	if _, err := h.db.App.Exec(context.Background(), `DELETE FROM carteira_lotes`); err == nil {
		t.Fatal("o histórico da carteira é só de inclusão")
	}
}

func TestCarteiraTransferirPorRegiaoEFilaSemVendedor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Carteira Filtro")
	_, v2 := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Dois Filtro", []string{"rotas.visitar"}, []string{c.x.lojaA})
	adm := c.x.admin
	a := clienteSemVendedor(t, adm, "Recife A", map[string]any{"cidade": "Recife", "uf": "PE", "bairro": "Boa Viagem"})
	b := clienteSemVendedor(t, adm, "Recife B", map[string]any{"cidade": "Recife", "uf": "PE", "bairro": "Casa Forte"})
	olinda := clienteSemVendedor(t, adm, "Olinda", map[string]any{"cidade": "Olinda", "uf": "PE", "bairro": "Varadouro"})
	// a região nasce depois dos clientes: eles ficam na fila
	rg := adm.do("POST", "/v1/carteira/regioes", map[string]any{"nome": "Recife", "tipo": "cidade", "uf": "PE", "cidade": "Recife", "vendedor_id": c.vendID})
	expect(t, rg, 201)
	regiao := rg.M()["id"].(string)

	pv := adm.do("POST", "/v1/carteira/transferir/previa", map[string]any{"para_vendedor_id": v2, "regiao_id": regiao})
	expect(t, pv, 200)
	if pv.M()["clientes"] != float64(2) || pv.M()["meta_valor"] != "0.00" {
		t.Fatalf("prévia por região: %s", pv.Body)
	}
	expect(t, adm.do("POST", "/v1/carteira/transferir/previa", map[string]any{"para_vendedor_id": v2, "regiao_id": uuid.NewString()}), 404)
	expect(t, adm.do("POST", "/v1/carteira/transferir", map[string]any{"para_vendedor_id": v2, "regiao_id": regiao, "chave": "k-" + uuid.NewString()}), 200)
	if vendedorDoCliente(t, adm, a) != v2 || vendedorDoCliente(t, adm, b) != v2 || vendedorDoCliente(t, adm, olinda) != nil {
		t.Fatal("só os clientes da região saem da fila")
	}
	// por cidade, sem acento nem caixa
	r := adm.do("POST", "/v1/carteira/transferir", map[string]any{"para_vendedor_id": c.vendID, "cidade": "OLINDA", "uf": "pe"})
	expect(t, r, 200)
	if r.M()["clientes"] != float64(1) || r.M()["de_vendedor_id"] != nil || vendedorDoCliente(t, adm, olinda) != c.vendID {
		t.Fatalf("por cidade: %s", r.Body)
	}
}

func TestCarteiraPermissoesEIsolamento(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Carteira Perm A")
	b, _ := h.empresa("Carteira Perm B")
	adm := c.x.admin
	_, v2 := funcionarioComAcesso(t, h, adm, "Vendedor Dois Perm", []string{"rotas.visitar"}, []string{c.x.lojaA})
	rg := adm.do("POST", "/v1/carteira/regioes", map[string]any{"nome": "Centro", "tipo": "cidade", "uf": "BA", "cidade": "Salvador", "vendedor_id": c.vendID})
	expect(t, rg, 201)
	regiao := rg.M()["id"].(string)
	lote := adm.do("POST", "/v1/carteira/transferir", map[string]any{"de_vendedor_id": c.vendID, "para_vendedor_id": v2, "cliente_ids": []string{c.clientes[0]}})
	expect(t, lote, 200)

	// quem só vê não cria região, não prevê nem transfere
	soVer, _ := usuarioNoGrupo(t, h, adm, "Carteira So Ver", []string{"cadastros.carteira.ver"})
	expect(t, soVer.do("GET", "/v1/carteira/regioes", nil), 200)
	expect(t, soVer.do("GET", "/v1/carteira/lotes", nil), 200)
	expect(t, soVer.do("POST", "/v1/carteira/regioes", map[string]any{"nome": "X", "tipo": "cidade", "uf": "BA", "cidade": "Y", "vendedor_id": v2}), 403)
	expect(t, soVer.do("PUT", "/v1/carteira/regioes/"+regiao, map[string]any{"nome": "X", "tipo": "cidade", "uf": "BA", "cidade": "Y", "vendedor_id": v2}), 403)
	expect(t, soVer.do("DELETE", "/v1/carteira/regioes/"+regiao, nil), 403)
	expect(t, soVer.do("POST", "/v1/carteira/transferir/previa", map[string]any{"para_vendedor_id": v2}), 403)
	expect(t, soVer.do("POST", "/v1/carteira/transferir", map[string]any{"para_vendedor_id": v2}), 403)
	semNada, _ := usuarioNoGrupo(t, h, adm, "Carteira Sem Nada", []string{})
	expect(t, semNada.do("GET", "/v1/carteira/regioes", nil), 403)
	expect(t, semNada.do("GET", "/v1/carteira/lotes/"+lote.M()["id"].(string)+"/clientes", nil), 403)

	// outra empresa não vê regiões, lotes nem movimenta cliente ou vendedor da empresa A
	if r := b.do("GET", "/v1/carteira/regioes", nil); r.Status != 200 || r.M()["total"] != float64(0) {
		t.Fatalf("B viu regiões da A: %s", r.Body)
	}
	if r := b.do("GET", "/v1/carteira/lotes", nil); r.Status != 200 || r.M()["total"] != float64(0) {
		t.Fatalf("B viu lotes da A: %s", r.Body)
	}
	expect(t, b.do("GET", "/v1/carteira/lotes/"+lote.M()["id"].(string)+"/clientes", nil), 404)
	expect(t, b.do("PUT", "/v1/carteira/regioes/"+regiao, map[string]any{"nome": "X", "tipo": "cidade", "uf": "BA", "cidade": "Y", "vendedor_id": v2}), 404)
	expect(t, b.do("DELETE", "/v1/carteira/regioes/"+regiao, nil), 404)
	expect(t, b.do("POST", "/v1/carteira/transferir", map[string]any{"para_vendedor_id": v2, "cliente_ids": []string{c.clientes[1]}}), 422)
	ctx := context.Background()
	for _, tabela := range []string{"carteira_regioes", "carteira_lotes", "carteira_movimentos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
	// a FK composta barra misturar empresas
	tenantB := h.tenantDe(t, "Carteira Perm B")
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO carteira_regioes (tenant_id, nome, tipo, uf, cidade, vendedor_id) VALUES ($1, 'Mistura', 'cidade', 'BA', 'Salvador', $2)`, tenantB, v2); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}

func TestMCPCarteiraTransferirSoComAprovacao(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Carteira MCP")
	_, v2 := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Dois MCP", []string{"rotas.visitar"}, []string{c.x.lojaA})
	adm := c.x.admin
	// com a classe «cadastros» liberada, transferir carteira ainda espera uma pessoa
	regrasMCP(t, adm, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, adm, "Agente da carteira")

	if res := ag.chama("salvar_regiao_carteira", map[string]any{"nome": "Salvador", "tipo": "cidade", "uf": "BA", "cidade": "Salvador", "vendedor_id": c.vendID}); res.IsError {
		t.Fatalf("salvar_regiao_carteira: %s", textoMCP(res))
	}
	if res := ag.chama("listar_regioes_carteira", map[string]any{}); res.IsError || !strings.Contains(textoMCP(res), "Salvador") {
		t.Fatalf("listar_regioes_carteira: %s", textoMCP(res))
	}
	// o esquema da ferramenta recusa propriedade desconhecida: a prévia não tem «chave» (só a transferência, que repete sem mover de novo)
	filtro := map[string]any{"de_vendedor_id": c.vendID, "para_vendedor_id": v2, "cliente_ids": []string{c.clientes[0], c.clientes[1]}}
	args := map[string]any{"chave": "mcp-" + uuid.NewString()}
	for k, v := range filtro {
		args[k] = v
	}
	if res := ag.chama("previa_transferencia_carteira", filtro); res.IsError || !strings.Contains(textoMCP(res), `"clientes":2`) {
		t.Fatalf("previa_transferencia_carteira: %s", textoMCP(res))
	}
	args["justificativa_pedido"] = "Férias do vendedor"
	id := pendenteDe(t, ag.chama("transferir_carteira", args))
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE vendedor_id = $1`, v2) != 0 {
		t.Fatal("o pedido não pode transferir antes da aprovação")
	}
	expect(t, adm.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE vendedor_id = $1`, v2) != 2 || h.sysInt(t, `SELECT count(*) FROM carteira_lotes`) != 1 {
		t.Fatal("aprovado, a carteira deveria ter passado e o lote ficado no histórico")
	}
	if res := ag.chama("historico_carteira", map[string]any{}); res.IsError || !strings.Contains(textoMCP(res), `"clientes":2`) {
		t.Fatalf("historico_carteira: %s", textoMCP(res))
	}
	// sem cliente algum no filtro, o pedido nem abre
	if res := ag.chama("transferir_carteira", map[string]any{"de_vendedor_id": c.vendID, "para_vendedor_id": v2, "cliente_ids": []string{c.clientes[0]}}); !res.IsError {
		t.Fatalf("cliente que já é do destino: a ferramenta deveria recusar antes de pedir aprovação: %s", textoMCP(res))
	}
}
