package app_test

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/perms"
)

func todasPermissoesCatalogo() []string {
	var todas []string
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			todas = append(todas, p.Chave)
		}
	}
	return todas
}

// prepararFixturesVarredura cria recursos reais (anexos, campo extra, importações, conexão de integração) e fixa os slugs de
// catálogo (relatório e provedor) em varreduraFixos para as rotas que precisam achar o recurso antes de decidir a permissão
// (TEST-01b). Cada rota que apaga ou conclui recebe um recurso próprio para não afetar as outras na mesma varredura.
func prepararFixturesVarredura(t *testing.T, h *harness, admin *client) {
	t.Helper()
	r := admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Prova Seg"})
	expect(t, r, 201)
	cliID := r.M()["id"].(string)

	r = admin.upload("/v1/anexos?entidade=cliente&entidade_id="+cliID, "prova-ver.txt", []byte("conteudo"))
	expect(t, r, 201)
	anexoVer := r.M()["id"].(string)

	r = admin.upload("/v1/anexos?entidade=cliente&entidade_id="+cliID, "prova-excluir.txt", []byte("conteudo"))
	expect(t, r, 201)
	anexoDel := r.M()["id"].(string)

	r = admin.do("POST", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Campo Prova Seg", "tipo": "texto"})
	expect(t, r, 201)
	campoID := r.M()["id"].(string)

	csvCli := []byte("Nome\nCliente Imp Prova\n")
	r = admin.upload("/v1/clientes/importacoes", "clientes.csv", csvCli)
	expect(t, r, 201)
	impCli1 := r.M()["id"].(string)
	r = admin.upload("/v1/clientes/importacoes", "clientes2.csv", csvCli)
	expect(t, r, 201)
	impCli2 := r.M()["id"].(string)

	csvProd := []byte("Nome;Valor de venda\nProduto Imp Prova;10,00\n")
	r = admin.upload("/v1/produtos/importacoes", "produtos.csv", csvProd)
	expect(t, r, 201)
	impItem1 := r.M()["id"].(string)
	r = admin.upload("/v1/produtos/importacoes", "produtos2.csv", csvProd)
	expect(t, r, 201)
	impItem2 := r.M()["id"].(string)

	// provedor «mp» não é pessoal e ainda não tem conector ativo: desconectada evita qualquer chamada externa quando «com tudo» roda.
	var connID string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO integracoes_conexoes (id, tenant_id, provedor, apelido, ambiente, estado)
		SELECT gen_random_uuid(), tenant_id, 'mp', 'Conexão Prova', 'producao', 'desconectada' FROM lojas WHERE id = $1 RETURNING id::text`, lojaDe(t, admin)).Scan(&connID); err != nil {
		t.Fatal(err)
	}

	// PERM-16b: um crédito de verdade (quem concede e quem recebe são pessoas diferentes)
	var grupoVend string
	var grupos []map[string]any
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			grupoVend = g["id"].(string)
		}
	}
	expect(t, admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor Prova Seg", "email": fmt.Sprintf("credito%d@prova.nitrous.test", seq.Add(1)),
		"lojas": []string{lojaDe(t, admin)}, "acesso": map[string]any{"permitir": true, "grupo_id": grupoVend, "senha": "vendedor-123"}}), 201)
	var creditoID string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO creditos_preautorizados (id, tenant_id, vendedor_id, valor, validade, criado_por, criado_por_nome)
		SELECT gen_random_uuid(), l.tenant_id, v.id, 10, current_date, a.id, 'Prova' FROM lojas l
		JOIN LATERAL (SELECT id FROM users WHERE tenant_id = l.tenant_id ORDER BY created_at DESC, id LIMIT 1) v ON true
		JOIN LATERAL (SELECT id FROM users WHERE tenant_id = l.tenant_id AND id <> v.id ORDER BY created_at, id LIMIT 1) a ON true
		WHERE l.id = $1 RETURNING id::text`, lojaDe(t, admin)).Scan(&creditoID); err != nil {
		t.Fatal(err)
	}

	// link de pagamento de uma conta a receber, direto no banco (o provedor está desconectado): o envio por e-mail confere a permissão
	var contas struct{ Items []map[string]any }
	admin.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&contas)
	porCampo := func(path, campo, valor string) any {
		for _, x := range lista(t, admin, path) {
			if x[campo] == valor {
				return x["id"]
			}
		}
		t.Fatalf("sem %s=%s em %s", campo, valor, path)
		return nil
	}
	r = admin.do("POST", "/v1/financeiro/contas-a-receber", map[string]any{"descricao": "Conta do link", "competencia": "2026-11-01", "vencimento": "2026-12-10", "valor": "10,00",
		"plano_conta_id": porCampo("/v1/financeiro/plano-contas", "codigo", "2.1.1"), "forma_pagamento_id": porCampo("/v1/financeiro/formas-pagamento", "tipo", "boleto"), "conta_bancaria_id": contas.Items[0]["id"]})
	expect(t, r, 201)
	var linkID string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO mp_cobrancas (id, tenant_id, loja_id, conexao_id, lancamento_id, init_point, valor, situacao, expira_em)
		SELECT gen_random_uuid(), tenant_id, loja_id, $2, id, 'https://mp.nitrous.test/x', 10, 'ativa', now() + interval '1 day' FROM lancamentos WHERE id = $1 RETURNING id::text`,
		r.M()["id"], connID).Scan(&linkID); err != nil {
		t.Fatal(err)
	}

	r = admin.do("POST", "/v1/fiscal/regras-ncm", map[string]any{"ncm": "22021000", "regras": []map[string]any{{"grupo_tributacao": "Prova Seg"}}})
	expect(t, r, 201)
	regraNCM := r.M()["id"].(string)

	// NF-e em rascunho, direto no banco: as rotas do servidor reserva (svc-55) conferem a loja da nota
	var notaID string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, emissao)
		SELECT gen_random_uuid(), tenant_id, id, 55, 990001, gen_random_uuid()::text, now() FROM lojas WHERE id = $1 RETURNING id::text`, lojaDe(t, admin)).Scan(&notaID); err != nil {
		t.Fatal(err)
	}
	// orçamento e venda com assinatura presencial e foto da fachada (LX-11), para a rota da foto achar o arquivo
	r = admin.do("POST", "/v1/produtos", produto(carregarBase(t, admin), "Item da foto", nil))
	expect(t, r, 201)
	orcFoto, venFoto := orcamentoAssinadoComFoto(t, admin, cliID, r.M()["id"].(string)), orcamentoAssinadoComFoto(t, admin, cliID, r.M()["id"].(string))
	expect(t, admin.do("POST", "/v1/orcamentos/"+venFoto+"/gerar-venda", map[string]any{}), 200)

	fixos := map[string]string{
		"obter-regra-ncm:id":                regraNCM,
		"atualizar-regra-ncm:id":            regraNCM,
		"excluir-regra-ncm:id":              regraNCM,
		"salvar-modelo-email-fiscal:modelo": "nfe",
		"foto-assinatura-orcamento:id":      orcFoto,
		"foto-assinatura-venda:id":          venFoto,
		"enviar-link-mercado-pago:id":       linkID,
		"baixar-anexo:id":                   anexoVer,
		"excluir-anexo:id":                  anexoDel,
		"excluir-campo-extra:id":            campoID,
		"obter-importacao:id":               impCli1,
		"mapear-importacao:id":              impCli1,
		"confirmar-importacao:id":           impCli2,
		"obter-importacao-itens:id":         impItem1,
		"mapear-importacao-itens:id":        impItem1,
		"confirmar-importacao-itens:id":     impItem2,
		"gerar-relatorio:id":                "clientes",
		"exportar-relatorio:id":             "clientes",
		"autorizar-impressao-relatorio:id":  "clientes",
		"revogar-credito-preautorizado:id":  creditoID,
		// a fonte é conferida antes da permissão dela, como na exportação
		"autorizar-impressao-personalizado:fonte": "clientes",
		"iniciar-conexao-integracao:provedor":     "mp",
		"conectar-integracao-chaves:provedor":     "mp",
		"trocar-credenciais-integracao:id":        connID,
		"testar-conexao-integracao:id":            connID,
		"desconectar-conexao-integracao:id":       connID,
		"disponibilidade-nfe-svc:id":              notaID,
		"emitir-nfe-svc:id":                       notaID,
	}
	for k, v := range fixos {
		varreduraFixos[k] = v
	}
	t.Cleanup(func() {
		for k := range fixos {
			delete(varreduraFixos, k)
		}
	})
}

// orcamentoAssinadoComFoto cria um orçamento com assinatura presencial e foto, e devolve o id.
func orcamentoAssinadoComFoto(t *testing.T, admin *client, cliente, produtoID string) string {
	t.Helper()
	r := admin.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": produtoID, "quantidade": "1"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, admin.do("POST", "/v1/orcamentos/"+id+"/assinatura-presencial", map[string]any{"nome": "Cliente Prova Seg", "imagem": png1x1, "foto": jpegMini, "hash_esperado": assinaturaDe(r)["hash_atual"]}), 200)
	return id
}

// derrubaSessao: rotas que podem revogar a sessão de quem chama (sair, trocar senha, 2FA, revogar). Rodam por último, para
// não invalidar o token do usuário "com tudo" no meio da prova.
func derrubaSessao(id string) bool {
	for _, k := range []string{"logout", "senha", "sessao", "sessoes", "duas-etapas", "revogar", "excluir-conta", "desligar"} {
		if strings.Contains(id, k) {
			return true
		}
	}
	return false
}

// TestPermSemProvaRotas fecha SEG-08/09 (TEST-01): prova os dois lados da permissão em toda rota autenticada que responde 403 a
// quem não tem nenhuma. Usa a mesma montagem de requisição da varredura (requisicaoDaRota) e dois usuários não administradores: um
// grupo sem nenhuma permissão e um grupo com TODAS as do catálogo.
//   - sem permissão: 403 (já é a regra da varredura);
//   - com todas: uma resposta que NÃO seja 403, 401 (sessão inválida), 429 (limite de taxa) nem 5xx, que não provam nada.
//
// Divisão com a varredura: rota que NÃO responde 403 sem permissão é da varredura (livres ou semProvaIDs, com motivo); rota que
// responde 403 é daqui. Quem sai de semProvaIDs passa a responder 403 e entra aqui sozinho: não há rota entre os dois testes.
func TestPermSemProvaRotas(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Prova")
	nada, lojaNada := usuarioNoGrupo(t, h, admin, "Sem nada", []string{})
	// valores que a varredura não adivinha: a loja da própria pessoa (a checagem de loja não responde 403 antes da de permissão) e
	// escolhas de texto livre que o service valida antes de conferir a permissão (tipo, fonte)
	for k, v := range map[string]string{
		"loja_id": lojaNada, "obter-dados-empresa:id": lojaNada, "salvar-cobranca-loja:id": lojaNada,
		"relatorio-roi:tipo": "campanhas", "enviar-lote-migracao:tipo": "pessoas", "fonte": "clientes",
	} {
		varreduraFixos[k] = v
	}
	t.Cleanup(func() {
		for k := range varreduraFixos {
			delete(varreduraFixos, k)
		}
	})
	prepararFixturesVarredura(t, h, admin)
	tudo, _ := usuarioNoGrupo(t, h, admin, "Com tudo", todasPermissoesCatalogo())

	doc := h.app.API.OpenAPI()
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	type rota struct {
		m, p string
		op   *huma.Operation
	}
	var rotas []rota
	existentes := map[string]bool{}
	for _, p := range paths {
		item := doc.Paths[p]
		for _, x := range []struct {
			m  string
			op *huma.Operation
		}{{"GET", item.Get}, {"POST", item.Post}, {"PUT", item.Put}, {"PATCH", item.Patch}, {"DELETE", item.Delete}} {
			if x.op == nil {
				continue
			}
			existentes[x.op.OperationID] = true
			if len(x.op.Security) > 0 {
				rotas = append(rotas, rota{x.m, p, x.op})
			}
		}
	}
	// as que podem derrubar a sessão por último (ordem estável)
	sort.SliceStable(rotas, func(i, j int) bool {
		return !derrubaSessao(rotas[i].op.OperationID) && derrubaSessao(rotas[j].op.OperationID)
	})

	var semProva, falhas, inconclusivas []string
	var velhasExcecao []string
	for _, r := range rotas {
		rn := nada.send(requisicaoDaRota(h, doc, r.m, r.p, r.op, nada.token))
		if rn.Status != 403 {
			continue // livres e semProvaIDs: coberto por TestPermVarreduraRotasSemPermissao
		}
		rt := tudo.send(requisicaoDaRota(h, doc, r.m, r.p, r.op, tudo.token))
		rotulo := fmt.Sprintf("%s %s (%s) -> %d", r.m, r.p, r.op.OperationID, rt.Status)
		corpo := strings.TrimSpace(string(rt.Body))
		corpo = corpo[:min(120, len(corpo))]
		switch {
		case rt.Status == 401 || rt.Status == 429:
			falhas = append(falhas, rotulo+": não prova nada (sessão ou limite de taxa): "+corpo)
		case rt.Status >= 500:
			falhas = append(falhas, rotulo+": erro do servidor com a permissão: "+corpo)
		case rt.Status != 403:
			// provada: 403 sem a permissão e outra resposta com ela; se a rota ainda constava da lista de exceções, a entrada ficou velha
			if _, ok := motivosExigeMaisQueTodas[r.op.OperationID]; ok {
				velhasExcecao = append(velhasExcecao, r.op.OperationID)
			}
		default:
			if motivo, ok := exigeMaisQueTodas(r.op.OperationID); ok {
				semProva = append(semProva, rotulo+": "+motivo)
			} else {
				inconclusivas = append(inconclusivas, rotulo+": "+corpo)
			}
		}
	}
	// o token do usuário "com tudo" continua valendo: nenhuma rota da prova derrubou a sessão
	expect(t, tudo.do("GET", "/v1/auth/me", nil), http.StatusOK)
	t.Logf("rotas que respondem 403 também a quem tem todas as permissões (motivo conferido):\n  %s", strings.Join(semProva, "\n  "))
	if len(falhas) > 0 {
		t.Errorf("a prova com todas as permissões não vale nestas rotas:\n  %s", strings.Join(falhas, "\n  "))
	}
	if len(inconclusivas) > 0 {
		t.Errorf("estas rotas respondem 403 até a quem tem TODAS as permissões do catálogo: a permissão não está no catálogo ou a rota está inalcançável. Confira e, se for legítimo, acrescente a exigeMaisQueTodas com o motivo:\n  %s", strings.Join(inconclusivas, "\n  "))
	}
	// guarda: a lista de exceções só encolhe: a rota que passou a responder (não-403) a quem tem todas as permissões, ou que saiu da
	// API, reprova em vez de ficar como desculpa velha
	if len(velhasExcecao) > 0 {
		t.Errorf("exigeMaisQueTodas tem rotas que já respondem a quem tem todas as permissões: tire as entradas: %s", strings.Join(velhasExcecao, ", "))
	}
	for id := range motivosExigeMaisQueTodas {
		if !existentes[id] {
			t.Errorf("exigeMaisQueTodas tem %q, que não é uma operação da API", id)
		}
	}
	// guarda: todo id de semProvaIDs é uma operação que existe (um erro de digitação deixaria a rota fora dos dois testes)
	for _, id := range semProvaIDs {
		if !existentes[id] {
			t.Errorf("semProvaIDs tem %q, que não é uma operação da API", id)
		}
	}
}

// Quem tem só "itens.servicos.importar" importa serviços (a permissão não existia no catálogo: só administrador importava).
func TestPermImportarServicosPorGrupo(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Importar Servicos")
	com, _ := usuarioNoGrupo(t, h, admin, "Importa servicos", []string{"itens.servicos.importar"})
	sem, _ := usuarioNoGrupo(t, h, admin, "Sem importar servicos", []string{"itens.servicos.ver"})
	csv := []byte("nome;preco\nServico de teste;10,00\n")
	expect(t, sem.upload("/v1/servicos/importacoes", "servicos.csv", csv), 403)
	if r := com.upload("/v1/servicos/importacoes", "servicos.csv", csv); r.Status == 403 {
		t.Fatalf("itens.servicos.importar devia liberar a importação: %d %s", r.Status, r.Body)
	}
	expect(t, sem.do("GET", "/v1/servicos/importacoes", nil), 403)
	if r := com.do("GET", "/v1/servicos/importacoes", nil); r.Status == 403 {
		t.Fatalf("itens.servicos.importar devia liberar o histórico: %d %s", r.Status, r.Body)
	}
}

// TestPermRotasComRecursoReal complementa TEST-01b nas rotas cujo comportamento esperado com recurso real não é 403:
//   - obter-logo-loja: qualquer pessoa logada lê o logo da própria loja (Shell), e outra loja responde 403 (RequireLoja);
//   - obter-aprovacao-mcp e leitura/geração/exportação de relatório personalizado: escondem com 404 para quem não pode ver, e respondem 200 com permissão;
//   - rotas com correção de ordem (migração, repetir lote de notas, duplicar personalizado): 403 mesmo com id inexistente, sem vazar existência.
func TestPermRotasComRecursoReal(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Recurso Real")
	nada := usuarioComLojas(t, h, x.admin, "Sem nada real", []string{}, []string{x.lojaA})
	tudo := usuarioComLojas(t, h, x.admin, "Com tudo real", todasPermissoesCatalogo(), []string{x.lojaA, x.lojaB})

	// obter-logo-loja: própria loja liberada (200), outra loja bloqueada por escopo de loja (403)
	expect(t, nada.do("GET", "/v1/lojas/"+x.lojaA+"/logo", nil), 200)
	expect(t, nada.do("GET", "/v1/lojas/"+x.lojaB+"/logo", nil), 403)
	expect(t, tudo.do("GET", "/v1/lojas/"+x.lojaB+"/logo", nil), 200)

	// obter-aprovacao-mcp: pedido de outro usuário/agente fica oculto com 404 sem permissão; com todas as permissões, 200
	regrasMCP(t, x.admin, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, x.admin, "Agente Prova Seg")
	pedID := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente MCP Prova"}))
	expect(t, nada.do("GET", "/v1/aprovacoes-mcp/"+pedID, nil), 404)
	expect(t, tudo.do("GET", "/v1/aprovacoes-mcp/"+pedID, nil), 200)

	// relatório personalizado compartilhado com «todos»: oculto com 404 sem permissão da fonte; 200 com todas as permissões
	r := x.admin.do("POST", "/v1/relatorios-personalizados", entradaPers("Relatório Prova Seg", "todos", map[string]any{"fonte": "clientes", "colunas": []string{"nome_razao"}}))
	expect(t, r, 201)
	relID := r.M()["id"].(string)
	expect(t, nada.do("GET", "/v1/relatorios-personalizados/"+relID, nil), 404)
	expect(t, nada.do("GET", "/v1/relatorios-personalizados/"+relID+"/gerar", nil), 404)
	expect(t, nada.do("GET", "/v1/relatorios-personalizados/"+relID+"/exportar?formato=csv", nil), 404)
	expect(t, tudo.do("GET", "/v1/relatorios-personalizados/"+relID, nil), 200)
	expect(t, tudo.do("GET", "/v1/relatorios-personalizados/"+relID+"/gerar", nil), 200)
	expect(t, tudo.do("GET", "/v1/relatorios-personalizados/"+relID+"/exportar?formato=csv", nil), 200)

	// rotas corrigidas (permissão fixa conferida antes da busca por id): 403 sem permissão e 404 com todas, sem vazar existência
	aleatorio := uuid.NewString()
	for _, c := range []struct {
		metodo, path string
		corpo        any
	}{
		{"POST", "/v1/migracao-gestaoclick/lotes/" + aleatorio + "/previa", map[string]any{}},
		{"POST", "/v1/migracao-gestaoclick/lotes/" + aleatorio + "/confirmar", nil},
		{"POST", "/v1/fiscal/notas-lote/" + aleatorio + "/repetir", nil},
		{"POST", "/v1/relatorios-personalizados/" + aleatorio + "/duplicar", nil},
	} {
		expect(t, nada.do(c.metodo, c.path, c.corpo), 403)
		expect(t, tudo.do(c.metodo, c.path, c.corpo), 404)
	}
}

// exigeMaisQueTodas: rotas que respondem 403 mesmo a um grupo com todas as permissões do catálogo, com o motivo conferido.
func exigeMaisQueTodas(id string) (string, bool) {
	if strings.HasPrefix(id, "contador-") {
		return "portal do contador: só conta de contador", true
	}
	m, ok := motivosExigeMaisQueTodas[id]
	return m, ok
}

var motivosExigeMaisQueTodas = map[string]string{
	"salvar-recursos-nfe":                   "só administrador pelo navegador liga veículo, retenções e regras por NCM na nota (nota-55)",
	"salvar-contingencia-svc":               "só administrador pelo navegador liga a emissão pelo servidor reserva (svc-55)",
	"definir-substituicao-nfse":             "só administrador pelo navegador liga a substituição de NFS-e (nfse-55)",
	"definir-obra-nfse":                     "só administrador pelo navegador liga os dados de obra na NFS-e (nfse-55)",
	"definir-ibscbs-producao-nfse":          "só administrador pelo navegador libera o IBS/CBS da NFS-e em produção (rtc-55)",
	"definir-ibscbs-homologacao-nfse":       "só administrador pelo navegador liga o IBS/CBS das NFS-e de homologação (natureza-56)",
	"definir-leiaute-102-nfse":              "só administrador pelo navegador liga o leiaute 1.02 da NFS-e (nfse102-56)",
	"vendedores-prospeccao":                 "só administrador (grupo Administração), não uma permissão de catálogo",
	"apagar-prospeccao":                     "só administrador",
	"iniciar-emergencia":                    "PERM-26: só o dono da empresa e quem ele marcou entram em emergência; não é uma permissão de catálogo",
	"salvar-config-emergencia":              "PERM-26: só o dono da empresa escolhe quem pode usar a emergência; não é uma permissão de catálogo",
	"encaminhar-prospeccao":                 "só administrador",
	"listar-sugestoes-integracao":           "administração do produto (dono da plataforma)",
	"encerrar-primeiro-acesso":              "só quem criou a empresa",
	"trocar-email-confirmacao":              "regra fixa: o e-mail muda na ficha de funcionário",
	"trocar-empresa":                        "só quem tem vínculo ativo no grupo econômico com a empresa de destino",
	"salvar-config-leads":                   "só administrador (grupo Administração)",
	"gerar-link-leads":                      "só administrador (grupo Administração)",
	"publicar-comunicado":                   "com acesso a poucas lojas só publica para as suas: o grupo «com tudo» não tem a loja do caminho/corpo",
	"situacao-exportacao-empresa":           "só quem administra a empresa, entrando pelo navegador",
	"pedir-exportacao-empresa":              "só quem administra a empresa, entrando pelo navegador",
	"ver-exportacao-empresa":                "só quem administra a empresa, entrando pelo navegador",
	"autorizar-download-exportacao-empresa": "só quem administra a empresa, entrando pelo navegador",
	"confiar-meu-aparelho":                  "somente o administrador pode confiar em um aparelho",
	"salvar-orcamento-despesas":             "só quem acessa todas as lojas",
	"gestao-grupo-economico":                "só o administrador da empresa",
	"convidar-para-grupo":                   "só o administrador da empresa",
	"aceitar-convite-de-grupo":              "só o administrador da empresa",
	"criar-empresa-no-grupo":                "só o administrador da empresa",
	"criar-transferencia":                   "a loja do corpo é aleatória: sem acesso à loja vem antes da permissão",
	"revogar-vinculo-de-grupo":              "só o administrador da empresa",
}
