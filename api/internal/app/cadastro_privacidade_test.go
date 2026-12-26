package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/cadastros"
)

// CAD-02: direitos do titular (LGPD): relatório de dados e anonimização.

// cenPrivacidade monta o cenário de vendas com dois clientes de documentos diferentes (sem depender do bloqueio de documento repetido).
func cenPrivacidade(t *testing.T, h *harness, nome string) cenMescla {
	t.Helper()
	var k cenMescla
	k.c, _ = h.empresa(nome)
	k.tenant = h.tenantDe(t, nome)
	k.x = montarVendas(t, k.c) // cria o cliente «Mercado Serra» (11222333000181)
	k.destino = k.x.cliente
	k.origem = novaPessoa(t, k.c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado da Serra", "documento": "11444777000161",
		"email": "origem@serra.nitrous.test", "telefone": "(75) 3221-0000", "observacoes": "Paga sempre no dia 10.",
		"enderecos": []map[string]any{{"cep": "44001-000", "logradouro": "Rua das Flores", "numero": "120", "cidade": "Feira de Santana", "uf": "BA"}},
		"contatos":  []map[string]any{{"nome": "Marcos", "valor": "(75) 99999-0000"}}})
	return k
}

// quitaContas deixa as contas da pessoa pagas (para a anonimização não ser barrada por conta em aberto).
func (k cenMescla) quitaContas(t *testing.T, h *harness, pessoa string) {
	t.Helper()
	h.sysExec(t, `UPDATE lancamentos SET situacao_id = (SELECT id FROM situacoes_financeiro WHERE tenant_id = $1 AND quitado LIMIT 1), valor_pago = valor, data_baixa = current_date WHERE pessoa_id = $2`, k.tenant, pessoa)
}

// comprasMarketplace cria uma conta de marketplace e um pedido, mensagem e pergunta do comprador ligados ao pedido da pessoa.
func (k cenMescla) comprasMarketplace(t *testing.T, h *harness, pedido, apelido, extComprador string) {
	t.Helper()
	h.sysExec(t, `INSERT INTO mkt_contas (id, tenant_id, canal, apelido, loja_id, ext_conta_id, situacao)
		SELECT gen_random_uuid(), $1, 'mercadolivre', 'Loja ML', id, 'conta-'||$2, 'conectada' FROM lojas WHERE tenant_id = $1 LIMIT 1 ON CONFLICT DO NOTHING`, k.tenant, extComprador)
	h.sysExec(t, `INSERT INTO mkt_pedidos (id, tenant_id, conta_id, ext_pedido_id, ext_pack_id, pedido_id, comprador_apelido)
		SELECT gen_random_uuid(), $1, id, 'ped-'||$3, 'pack-'||$3, $2, $4 FROM mkt_contas WHERE tenant_id = $1 AND ext_conta_id = 'conta-'||$3`, k.tenant, pedido, extComprador, apelido)
	h.sysExec(t, `INSERT INTO mkt_mensagens (id, tenant_id, conta_id, ext_id, ext_pack_id, comprador_ext_id, comprador, sentido, texto, em)
		SELECT gen_random_uuid(), $1, id, 'msg-'||$2, 'pack-'||$2, $2, $3, 'recebida', 'meu endereço é Rua X', now() FROM mkt_contas WHERE tenant_id = $1 AND ext_conta_id = 'conta-'||$2`, k.tenant, extComprador, apelido)
	h.sysExec(t, `INSERT INTO mkt_perguntas (id, tenant_id, conta_id, ext_id, comprador_ext_id, comprador, texto, resposta, criada_canal_em)
		SELECT gen_random_uuid(), $1, id, 'perg-'||$2, $2, $3, 'tem em estoque?', 'tem sim, fale comigo', now() FROM mkt_contas WHERE tenant_id = $1 AND ext_conta_id = 'conta-'||$2`, k.tenant, extComprador, apelido)
}

func TestPrivacidadeRelatorioSoDaPessoa(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Relatorio A")
	vendaD := k.venda(t, k.destino)
	k.comprasMarketplace(t, h, vendaD, "COMPRADOR_JOAO", "E1")
	h.sysExec(t, `INSERT INTO anotacoes (id, tenant_id, entidade, entidade_id, texto) VALUES (gen_random_uuid(), $1, 'cliente', $2, 'prefere entrega pela manhã')`, k.tenant, k.destino)
	outra := cenPrivacidade(t, h, "Priv Relatorio B")
	outra.venda(t, outra.destino)
	h.sysExec(t, `UPDATE pessoas SET nome = 'Cliente Secreto da B', email = 'segredo@b.nitrous.test' WHERE id = $1`, outra.destino)

	r := k.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "por e-mail", "solicitada_em": "2026-11-20"})
	expect(t, r, 200)
	corpo := string(r.Body)
	if strings.Contains(corpo, "Cliente Secreto da B") || strings.Contains(corpo, "segredo@b.nitrous.test") || strings.Contains(corpo, outra.destino) {
		t.Fatal("o relatório trouxe dado de outra empresa")
	}
	if strings.Contains(corpo, k.origem) {
		t.Fatal("o relatório trouxe dado de outro cadastro da mesma empresa")
	}
	var rel struct {
		PrazoEm string `json:"prazo_em"`
		Titular struct{ Nome, Email string }
		Secoes  []struct {
			Chave      string
			Quantidade int
		}
	}
	r.JSON(&rel)
	if rel.Titular.Nome != "Mercado Serra" || rel.PrazoEm != "2026-12-05" {
		t.Fatalf("titular ou prazo errados: %+v", rel)
	}
	tem := map[string]int{}
	for _, s := range rel.Secoes {
		tem[s.Chave] = s.Quantidade
	}
	if tem["mkt_pedidos.comprador_apelido"] != 1 || tem["mkt_mensagens.comprador"] != 1 || tem["mkt_perguntas.comprador"] != 1 || !strings.Contains(corpo, "COMPRADOR_JOAO") || !strings.Contains(corpo, "nao_incluido") {
		t.Fatalf("o relatório precisa trazer os dados do comprador de marketplace e o que ficou de fora: %v", tem)
	}
	if tem["pedidos.cliente_id"] != 1 || tem["lancamentos.pessoa_id"] == 0 || tem["anotacoes"] != 1 {
		t.Fatalf("faltou assunto no relatório: %v", tem)
	}
	// PDF
	r = k.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{})
	expect(t, r, 200)
	if !strings.HasPrefix(string(r.Body), "%PDF") {
		t.Fatal("o padrão é PDF")
	}
	if r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("o download tem de sair sem cache e com nosniff: %v", r.Header)
	}
	expect(t, k.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{"solicitante": "joao@gmail.com"}), 422)
	expect(t, k.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{"solicitante": "CPF 529.982.247-25"}), 422)
	// data no futuro
	expect(t, k.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{"solicitada_em": "2099-01-01"}), 422)
	// outra empresa não enxerga
	expect(t, outra.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{}), 404)
	// pedidos registrados, com prazo
	r = k.c.do("GET", "/v1/privacidade/solicitacoes?pessoa_id="+k.destino, nil)
	expect(t, r, 200)
	var l struct {
		Total int
		Items []struct {
			Tipo, Resultado, SolicitadaEm, PrazoEm string
			NoPrazo                                bool `json:"no_prazo"`
		}
	}
	r.JSON(&l)
	if l.Total != 1 || l.Items[0].Tipo != "relatorio" || l.Items[0].Resultado != "relatorio_gerado" {
		t.Fatalf("baixar de novo no mesmo dia reaproveita o pedido (um por dia): %s", r.Body)
	}
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade = 'cliente' AND entidade_id = $1 AND acao = 'relatorio_titular'`, k.destino) != 1 {
		t.Fatal("o relatório precisa de auditoria")
	}
}

func TestPrivacidadeAnonimizarRecusadaComContaEmAberto(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Recusa")
	k.venda(t, k.destino)
	h.sysExec(t, `UPDATE pessoas SET promo_email_consentimento = true, promo_email_origem = 'balcao' WHERE id = $1`, k.destino)
	rota := "/v1/clientes/" + k.destino + "/privacidade/anonimizar"
	expect(t, k.c.do("POST", rota, map[string]any{"confirmacao": "sim"}), 422) // confirmação forte
	r := k.c.do("POST", rota, map[string]any{"confirmacao": "anonimizar 999"})
	expect(t, r, 422)
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, k.destino).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	r = k.c.do("POST", rota, map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod), "solicitante": "no balcão"})
	expect(t, r, 200)
	var res struct {
		Resultado string
		Motivos   []string
	}
	r.JSON(&res)
	if res.Resultado != "recusado_bloqueado" || len(res.Motivos) == 0 || !strings.Contains(res.Motivos[0]+strings.Join(res.Motivos, ""), "em aberto") {
		t.Fatalf("com conta em aberto não anonimiza: %s", r.Body)
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND nome = 'Mercado Serra' AND anonimizado_em IS NULL AND NOT promo_email_consentimento`, k.destino) != 1 {
		t.Fatal("o cadastro fica como está, só sem consentimento de promoção")
	}
	if h.sysInt(t, `SELECT count(*) FROM mk_bloqueios WHERE tenant_id = $1 AND email_normalizado = 'compras@serra.nitrous.test'`, k.tenant) != 1 {
		t.Fatal("o e-mail deveria entrar na lista de bloqueio")
	}
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'anonimizacao_recusada'`, k.destino) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM titular_solicitacoes WHERE pessoa_id = $1 AND resultado = 'recusado_bloqueado'`, k.destino) != 1 {
		t.Fatal("a recusa precisa de auditoria e de registro do pedido")
	}
}

func TestPrivacidadeAnonimizarSubstituiOsDadosPessoais(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Anonimiza")
	ped := k.venda(t, k.origem) // venda do cliente com contatos e endereços
	k.quitaContas(t, h, k.origem)
	k.comprasMarketplace(t, h, ped, "COMPRADOR_MARIA", "E2")
	h.sysExec(t, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, dados) VALUES (gen_random_uuid(), $1, 'pedido', $2, 'atualizado', 'usuario', 'api', '{"total": 31.2, "status": "aprovado", "cliente_nome": "Mercado da Serra", "obs": "entregar na Rua das Flores"}')`, k.tenant, ped)
	h.sysExec(t, `UPDATE pedidos SET endereco_entrega = '{"logradouro":"Rua das Flores"}', observacoes = 'deixar com o Marcos' WHERE id = $1`, ped)
	h.sysExec(t, `INSERT INTO anotacoes (id, tenant_id, entidade, entidade_id, texto) VALUES (gen_random_uuid(), $1, 'cliente', $2, 'ligou pedindo prazo')`, k.tenant, k.origem)
	h.sysExec(t, `INSERT INTO cliente_ancoras (tenant_id, pessoa_id, lat, lng, origem) VALUES ($1, $2, -12.25, -38.95, 'manual')`, k.tenant, k.origem)
	h.sysExec(t, `UPDATE pessoas SET promo_email_consentimento = true, promo_email_origem = 'balcao' WHERE id = $1`, k.origem)
	// nota rejeitada não é «emitida»: fica intacta, com o XML e o destinatário como foram gravados
	h.sysExec(t, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, emissao, status, destinatario_id, destinatario, xml)
		SELECT gen_random_uuid(), $1, id, 55, 501, 'tok-priv-1', now(), 'rejeitada', $2, '{"nome":"Mercado da Serra"}', '<NFe>Mercado da Serra</NFe>' FROM lojas WHERE tenant_id = $1 LIMIT 1`, k.tenant, k.origem)
	h.sysExec(t, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, dados) VALUES (gen_random_uuid(), $1, 'cliente', $2, 'atualizado', 'usuario', 'api', '{"antes":{"nome":"Mercado da Serra"}}')`, k.tenant, k.origem)
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, k.origem).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	rota := "/v1/clientes/" + k.origem + "/privacidade/anonimizar"
	r := k.c.do("POST", rota, map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"anonimizado"`) {
		t.Fatalf("deveria anonimizar: %s", r.Body)
	}
	// cadastro
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND nome LIKE '[anonimizado]%' AND documento IS NULL AND email IS NULL AND telefone IS NULL
		AND observacoes IS NULL AND NOT ativo AND anonimizado_em IS NOT NULL AND busca NOT LIKE '%serra%' AND busca NOT LIKE '%11444777%'`, k.origem) != 1 {
		t.Fatal("o cadastro deveria ter marcadores no lugar do nome, documento e contatos")
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoa_contatos WHERE pessoa_id = $1`, k.origem) != 0 ||
		h.sysInt(t, `SELECT count(*) FROM pessoa_enderecos WHERE pessoa_id = $1 AND logradouro = '[anonimizado]' AND cep IS NULL`, k.origem) != 1 {
		t.Fatal("contatos somem e o endereço vira marcador")
	}
	// documentos: valor fica, dado pessoal sai (inclui a busca com o nome)
	if h.sysInt(t, `SELECT count(*) FROM pedidos WHERE id = $1 AND total > 0 AND endereco_entrega IS NULL AND observacoes IS NULL AND busca NOT LIKE '%serra%' AND busca NOT LIKE '%11444777%'`, ped) != 1 {
		t.Fatal("o pedido mantém o valor e perde endereço, observação e nome na busca")
	}
	if h.sysInt(t, `SELECT count(*) FROM lancamentos WHERE pessoa_id = $1 AND valor > 0`, k.origem) == 0 {
		t.Fatal("as contas ficam com os valores")
	}
	if h.sysInt(t, `SELECT count(*) FROM anotacoes WHERE entidade_id = $1 AND texto = '[anonimizado]'`, k.origem) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM cliente_ancoras WHERE pessoa_id = $1`, k.origem) != 0 {
		t.Fatal("anotação vira marcador e a localização é apagada")
	}
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'atualizado' AND dados::text NOT LIKE '%Serra%'`, k.origem) != 1 {
		t.Fatal("o histórico não pode guardar os dados antigos")
	}
	// marketplace: comprador, textos e id externo viram marcador
	if h.sysInt(t, `SELECT count(*) FROM mkt_pedidos WHERE pedido_id = $1 AND comprador_apelido = '[anonimizado]'`, ped) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM mkt_mensagens WHERE tenant_id = $1 AND comprador = '[anonimizado]' AND texto = '[anonimizado]' AND comprador_ext_id LIKE 'anon-%'`, k.tenant) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM mkt_perguntas WHERE tenant_id = $1 AND comprador = '[anonimizado]' AND texto = '[anonimizado]' AND resposta = '[anonimizado]'`, k.tenant) != 1 {
		t.Fatal("os dados do comprador de marketplace deveriam virar marcadores")
	}
	// histórico dos documentos: só a trilha sem dado pessoal
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade = 'pedido' AND entidade_id = $1 AND dados->>'anonimizado' = 'true' AND dados ? 'total' AND dados ? 'status' AND NOT dados ? 'cliente_nome' AND NOT dados ? 'obs'`, ped) != 1 {
		t.Fatal("o histórico do pedido deveria manter só a trilha fiscal e contábil")
	}
	// fiscal intacto
	if h.sysInt(t, `SELECT count(*) FROM notas_fiscais WHERE token = 'tok-priv-1' AND destinatario_id = $1 AND xml = '<NFe>Mercado da Serra</NFe>' AND destinatario->>'nome' = 'Mercado da Serra'`, k.origem) != 1 {
		t.Fatal("o XML e o destinatário da nota não mudam")
	}
	// consentimento: histórico fica, o vigente é revogado, e-mail na lista de bloqueio
	if h.sysInt(t, `SELECT count(*) FROM cliente_consentimentos WHERE cliente_id = $1 AND acao = 'revogado' AND origem = 'privacidade'`, k.origem) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM mk_bloqueios WHERE tenant_id = $1 AND email_normalizado = 'origem@serra.nitrous.test'`, k.tenant) != 1 {
		t.Fatal("consentimento revogado e e-mail bloqueado")
	}
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'anonimizado'`, k.origem) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM titular_solicitacoes WHERE pessoa_id = $1 AND resultado = 'anonimizado'`, k.origem) != 1 {
		t.Fatal("auditoria e registro do pedido")
	}
	// segunda vez: já anonimizado; o destino da outra pessoa não foi tocado
	expect(t, k.c.do("POST", rota, map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}), 409)
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND nome = 'Mercado Serra'`, k.destino) != 1 {
		t.Fatal("outro cadastro não pode ser tocado")
	}
}

func TestPrivacidadeAnonimizacaoParcialNaGuardaFiscal(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Parcial")
	k.venda(t, k.origem)
	k.quitaContas(t, h, k.origem)
	h.sysExec(t, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, emissao, status, destinatario_id, destinatario, xml)
		SELECT gen_random_uuid(), $1, id, 55, 601, 'tok-priv-parcial', now(), 'autorizada', $2, '{"nome":"Mercado da Serra"}', '<NFe>Mercado da Serra</NFe>' FROM lojas WHERE tenant_id = $1 LIMIT 1`, k.tenant, k.origem)
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, k.origem).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	rota := "/v1/clientes/" + k.origem + "/privacidade/anonimizar"
	corpo := map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)}
	r := k.c.do("POST", rota, corpo)
	expect(t, r, 200)
	var res struct {
		Resultado  string
		CompletaEm string `json:"completa_em"`
	}
	r.JSON(&res)
	ano := time.Now().Year() + 6
	if res.Resultado != "anonimizado_parcial" || res.CompletaEm != fmt.Sprintf("%d-01-01", ano) {
		t.Fatalf("dentro da guarda fiscal a anonimização é parcial: %s", r.Body)
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND nome = 'Mercado da Serra' AND documento IS NOT NULL AND email IS NULL AND telefone IS NULL AND observacoes IS NULL AND NOT ativo
		AND anonimizado_em IS NOT NULL AND anonimizacao_completa_em IS NOT NULL`, k.origem) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM pessoa_contatos WHERE pessoa_id = $1`, k.origem)+h.sysInt(t, `SELECT count(*) FROM pessoa_enderecos WHERE pessoa_id = $1`, k.origem) != 0 {
		t.Fatal("parcial: ficam só nome e documento; contatos e endereço saem")
	}
	if h.sysInt(t, `SELECT count(*) FROM notas_fiscais WHERE token = 'tok-priv-parcial' AND xml = '<NFe>Mercado da Serra</NFe>'`) != 1 {
		t.Fatal("a nota não muda")
	}
	expect(t, k.c.do("POST", rota, corpo), 409) // ainda dentro da guarda
	// passada a guarda: anonimização completa
	h.sysExec(t, `UPDATE notas_fiscais SET emissao = '2010-03-01' WHERE token = 'tok-priv-parcial'`)
	r = k.c.do("POST", rota, corpo)
	expect(t, r, 200)
	r.JSON(&res)
	if res.Resultado != "anonimizado" || h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND nome LIKE '[anonimizado]%' AND documento IS NULL AND anonimizacao_completa_em IS NULL`, k.origem) != 1 {
		t.Fatalf("depois da guarda fiscal a anonimização é completa: %s", r.Body)
	}
}

// Coluna de comprador (marketplace) nova sem tratamento de privacidade reprova aqui (revisão H1).
func TestPrivacidadeCompradorCompleto(t *testing.T) {
	h := setup(t)
	tratadas := cadastros.ColunasCompradorTratadas()
	// compras.comprador_id é o usuário da empresa que pediu a compra (tetos-57), não comprador de marketplace
	naoEPessoa := map[string]bool{"mkt_pedidos.frete_comprador": true, "mkt_contas.apelido": true, "mkt_oauth_estados.apelido": true, "integracoes_conexoes.apelido": true, "integracoes_oauth_estados.apelido": true,
		"compras.comprador_id": true}
	rows, err := h.db.Sys.Query(context.Background(), `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = 'public'
		AND (column_name ILIKE '%comprador%' OR column_name ILIKE '%buyer%' OR column_name ILIKE '%apelido%')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var tab, col string
		if err := rows.Scan(&tab, &col); err != nil {
			t.Fatal(err)
		}
		if k := tab + "." + col; !tratadas[k] && !naoEPessoa[k] {
			t.Errorf("%s parece dado de comprador/apelido e não tem tratamento (api/internal/cadastros/privacidade_marketplace.go) nem está em naoEPessoa", k)
		}
	}
}

func TestPrivacidadePermissoesEIsolamento(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Perm")
	b, _ := h.empresa("Priv Perm B")
	semPerm, _ := usuarioNoGrupo(t, h, k.c, "Sem privacidade", []string{"cadastros.clientes.ver", "cadastros.clientes.editar"})
	expect(t, semPerm.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{}), 403)
	expect(t, semPerm.do("GET", "/v1/privacidade/solicitacoes", nil), 403)
	soVer, _ := usuarioNoGrupo(t, h, k.c, "Privacidade sem editar", []string{"cadastros.clientes.ver", "cadastros.privacidade"})
	expect(t, soVer.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{}), 200)
	expect(t, soVer.do("POST", "/v1/clientes/"+k.destino+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR 1"}), 403)
	expect(t, h.anon().do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{}), 401)
	expect(t, b.do("POST", "/v1/clientes/"+k.destino+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR 1"}), 404)

	// chave de API / MCP: só lista; relatório e anonimização exigem pessoa logada
	ag, id := novoAgente(t, h, k.c, "Agente LGPD")
	res := ag.chama("listar_solicitacoes_titular", map[string]any{})
	if res.IsError {
		t.Fatalf("listar_solicitacoes_titular: %s", textoMCP(res))
	}
	_ = id

	// isolamento
	expect(t, k.c.do("POST", "/v1/clientes/"+k.destino+"/privacidade/relatorio", map[string]any{"formato": "json"}), 200)
	var l struct{ Total int }
	b.do("GET", "/v1/privacidade/solicitacoes", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("empresa B viu pedidos do titular da A")
	}
	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM titular_solicitacoes`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em titular_solicitacoes: %d (%v)", n, err)
	}
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO titular_solicitacoes (tenant_id, tipo, papel, pessoa_id, pessoa_codigo, prazo_em, resultado) VALUES ($1, 'relatorio', 'cliente', $2, 1, current_date, 'relatorio_gerado')`, h.tenantDe(t, "Priv Perm B"), k.destino)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	if _, err := h.db.App.Exec(ctx, `DELETE FROM titular_solicitacoes`); err == nil {
		t.Fatal("a tabela só recebe linhas")
	}
}

// Todo vínculo do mapa de pessoas (CAD-01) precisa dizer o que o relatório mostra e o que a anonimização faz com ele.
func TestPrivacidadeMapaCompleto(t *testing.T) {
	for _, v := range cadastros.VinculosPessoa() {
		if !cadastros.TratamentoPrivacidadeDe(v.Tabela, v.Coluna) {
			t.Errorf("%s.%s está no mapa de pessoas e não tem tratamento de privacidade (api/internal/cadastros/privacidade_mapa.go)", v.Tabela, v.Coluna)
		}
	}
}

func itoa(n int) string { return fmt.Sprint(n) }

// Revisão H-A, H-B, M-A, M-B, L1 e L4: conversas e ações da IA, pedidos do MCP, histórico da agenda e da visita, anexos de mensagem e
// fotos saem da base; a linha de anonimização no histórico fica; mensagem em andamento é bloqueada.
func TestPrivacidadeAnonimizarTextoLivreEArquivos(t *testing.T) {
	h := setup(t)
	k := cenPrivacidade(t, h, "Priv Texto Livre")
	k.quitaContas(t, h, k.origem)
	h.sysExec(t, `INSERT INTO ia_conversas (id, tenant_id, usuario_id, titulo) SELECT 'a0000000-0000-4000-8000-000000000001', $1, id, 'Cobrança do Mercado da Serra' FROM users LIMIT 1`, k.tenant)
	h.sysExec(t, `INSERT INTO ia_conversas (id, tenant_id, usuario_id, titulo) SELECT 'a0000000-0000-4000-8000-000000000002', $1, id, 'Outro assunto' FROM users LIMIT 1`, k.tenant)
	h.sysExec(t, `INSERT INTO ia_mensagens (id, tenant_id, conversa_id, usuario_id, papel, conteudo)
		SELECT gen_random_uuid(), $1, 'a0000000-0000-4000-8000-000000000001', id, 'usuario', 'ligue para o CNPJ 11444777000161' FROM users LIMIT 1`, k.tenant)
	h.sysExec(t, `INSERT INTO ia_mensagens (id, tenant_id, conversa_id, usuario_id, papel, conteudo)
		SELECT gen_random_uuid(), $1, 'a0000000-0000-4000-8000-000000000002', id, 'usuario', 'qual o saldo do caixa?' FROM users LIMIT 1`, k.tenant)
	h.sysExec(t, `INSERT INTO ia_acoes (id, tenant_id, conversa_id, usuario_id, ferramenta, argumentos, cartao, expira_em)
		SELECT 'a0000000-0000-4000-8000-0000000000a1', $1, NULL, id, 'cadastro_alterar', jsonb_build_object('cliente_id', $2::text), '{"titulo":"Alterar"}', now() + interval '1 day' FROM users LIMIT 1`, k.tenant, k.origem)
	h.sysExec(t, `INSERT INTO ia_acoes (id, tenant_id, conversa_id, usuario_id, ferramenta, argumentos, cartao, expira_em)
		SELECT 'a0000000-0000-4000-8000-0000000000a2', $1, NULL, id, 'caixa_ler', '{"x":1}', '{"titulo":"Ler"}', now() + interval '1 day' FROM users LIMIT 1`, k.tenant)
	h.sysExec(t, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, dados) VALUES (gen_random_uuid(), $1, 'ia_acao', 'a0000000-0000-4000-8000-0000000000a1', 'proposta', 'usuario', 'api', '{"cliente":"Mercado da Serra"}')`, k.tenant)
	h.sysExec(t, `INSERT INTO agenda_itens (id, tenant_id, tipo, titulo, descricao, inicio, dono_id, pessoa_id)
		SELECT 'a0000000-0000-4000-8000-0000000000b1', $1, 'tarefa', 'Ligar para o Marcos da Serra', '', now(), id, $2 FROM users LIMIT 1`, k.tenant, k.origem)
	h.sysExec(t, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, dados) VALUES (gen_random_uuid(), $1, 'agenda_item', 'a0000000-0000-4000-8000-0000000000b1', 'criado', 'usuario', 'api', '{"titulo":"Ligar para o Marcos da Serra"}')`, k.tenant)
	h.sysExec(t, `INSERT INTO msg_canais (id, tenant_id, tipo, provedor, ativo) VALUES ('a0000000-0000-4000-8000-0000000000c1', $1, 'whatsapp', 'fake', true)`, k.tenant)
	for i, estado := range []string{"pendente", "em_andamento", "enviada"} {
		h.sysExec(t, `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, tipo_mensagem, destino, texto, arquivo_ref, arquivo_nome, arquivo_tipo, chave_idempotencia, estado)
			VALUES (gen_random_uuid(), $1, 'a0000000-0000-4000-8000-0000000000c1', 'whatsapp', 'documento', '5575999990000', 'boleto do Mercado da Serra', $3, 'boleto.pdf', 'application/pdf', $4, $2)`,
			k.tenant, estado, "msg/"+estado+".pdf", "priv-"+itoa(i))
	}
	var cod int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, k.origem).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	r := k.c.do("POST", "/v1/clientes/"+k.origem+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)})
	expect(t, r, 200)
	// H-A
	if h.sysInt(t, `SELECT count(*) FROM ia_mensagens WHERE conversa_id = 'a0000000-0000-4000-8000-000000000001' AND conteudo = '[anonimizado]'`) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM ia_conversas WHERE id = 'a0000000-0000-4000-8000-000000000001' AND titulo = '[anonimizado]'`) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM ia_acoes WHERE id = 'a0000000-0000-4000-8000-0000000000a1' AND argumentos->>'anonimizado' = 'true'`) != 1 {
		t.Fatal("conversa e ação da IA que citam a pessoa deveriam virar marcador")
	}
	if h.sysInt(t, `SELECT count(*) FROM ia_mensagens WHERE conversa_id = 'a0000000-0000-4000-8000-000000000002' AND conteudo = 'qual o saldo do caixa?'`) != 1 ||
		h.sysInt(t, `SELECT count(*) FROM ia_acoes WHERE id = 'a0000000-0000-4000-8000-0000000000a2' AND argumentos->>'x' = '1'`) != 1 {
		t.Fatal("o que não cita a pessoa não pode ser apagado")
	}
	// H-B
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade IN ('ia_acao', 'agenda_item') AND dados::text LIKE '%Serra%'`) != 0 {
		t.Fatal("o histórico da IA e da agenda não pode guardar o nome")
	}
	// M-B e L4
	if h.sysInt(t, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND arquivo_ref <> ''`, k.tenant) != 0 ||
		h.sysInt(t, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'bloqueada'`, k.tenant) != 2 {
		t.Fatal("anexos saem das mensagens e as não enviadas ficam bloqueadas")
	}
	// M-C: o que foi apagado do armazenamento sai da fila
	if n := h.sysInt(t, `SELECT count(*) FROM arquivos_remocao_pendente WHERE tenant_id = $1`, k.tenant); n != 0 {
		t.Fatalf("a fila de remoção deveria esvaziar quando o armazenamento apaga: %d", n)
	}
	// L1: a linha da anonimização continua com o detalhe
	if h.sysInt(t, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'anonimizado' AND dados ? 'solicitacao_id'`, k.origem) != 1 {
		t.Fatal("o histórico da anonimização não pode ser apagado")
	}
}

func TestPrivacidadeIsolamentoFilaDeRemocao(t *testing.T) {
	h := setup(t)
	h.empresa("Priv Fila A")
	h.sysExec(t, `INSERT INTO arquivos_remocao_pendente (tenant_id, storage_key, origem) VALUES ($1, 'x/y.pdf', 'teste')`, h.tenantDe(t, "Priv Fila A"))
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM arquivos_remocao_pendente`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em arquivos_remocao_pendente: %d (%v)", n, err)
	}
}
