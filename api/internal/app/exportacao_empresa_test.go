package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"nitrous/api/internal/platform/db/dbtest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/exportacao"
	"nitrous/api/internal/platform/segredo"
)

// EXP-01: exportar todos os dados da empresa (ZIP com um CSV por assunto, XML das notas, anexos e LEIAME).

const rotaExp = "/v1/configuracoes/exportacao-empresa"

type cenarioExp struct {
	c                        cenarioPacote
	adm                      *client
	email                    string
	marcaCliente, marcaAnexo string
	chaveAPI, tokenPedido    string
	descLancamento           string
}

// semearExp monta uma empresa com cadastros, itens, uma venda, um lançamento com baixa, notas, um anexo e segredos (chave de API, senha, token).
func semearExp(t *testing.T, h *harness, nome string) cenarioExp {
	t.Helper()
	ctx := context.Background()
	e := cenarioExp{c: semearPacote(t, h, nome)}
	e.adm = e.c.x.admin
	if err := h.db.Sys.QueryRow(ctx, `SELECT email FROM users WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, e.c.tenant).Scan(&e.email); err != nil {
		t.Fatal(err)
	}
	x := montarVendas(t, e.adm)
	e.marcaCliente = "Cliente Exclusivo " + strings.ReplaceAll(nome, " ", "")
	r := e.adm.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": e.marcaCliente, "email": "exclusivo@nitrous.test"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	expect(t, e.adm.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}), 201)
	e.marcaAnexo = "conteudo-do-anexo-" + strings.ReplaceAll(nome, " ", "")
	expect(t, e.adm.upload("/v1/anexos?entidade=cliente&entidade_id="+cli, "contrato.txt", []byte(e.marcaAnexo)), 201)
	r = e.adm.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente exportação", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	e.chaveAPI = r.M()["chave"].(string)
	if err := h.db.Sys.QueryRow(ctx, `SELECT token FROM pedidos WHERE tenant_id = $1 LIMIT 1`, e.c.tenant).Scan(&e.tokenPedido); err != nil {
		t.Fatal(err)
	}
	e.descLancamento = "Aluguel do galpão " + strings.ReplaceAll(nome, " ", "")
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contas_bancarias (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'Conta da exportação')`, e.c.tenant); err != nil {
		t.Fatal(err)
	}
	var lanc uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, valor_pago, parcela, parcelas, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		VALUES (gen_random_uuid(), $1, $2, (SELECT coalesce(max(numero), 0) + 1 FROM lancamentos WHERE tenant_id = $1 AND loja_id = $2), 'pagar', $3, '2026-11-01', '2026-11-10', 1500.50, 1500.50, 1, 1, (SELECT id FROM plano_contas WHERE tenant_id = $1 ORDER BY codigo LIMIT 1), (SELECT id FROM formas_pagamento WHERE tenant_id = $1 ORDER BY id LIMIT 1), (SELECT id FROM contas_bancarias WHERE tenant_id = $1 ORDER BY id LIMIT 1), (SELECT id FROM situacoes_financeiro WHERE tenant_id = $1 ORDER BY padrao DESC, id LIMIT 1)) RETURNING id`, e.c.tenant, e.c.x.lojaA, e.descLancamento).Scan(&lanc); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamento_baixas (id, tenant_id, lancamento_id, data, valor, ator_nome) VALUES (gen_random_uuid(), $1, $2, '2026-11-10', 1500.50, 'Admin')`, e.c.tenant, lanc); err != nil {
		t.Fatal(err)
	}
	return e
}

func esperarExportacao(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	var m map[string]any
	dbtest.Esperar(t, func() bool {
		r := c.do("GET", rotaExp+"/"+id, nil)
		expect(t, r, 200)
		m = r.M()
		return m["status"] != "gerando"
	}, 30*time.Second, func() string { return "a exportação não terminou" }, 100*time.Millisecond)
	return m
}

// pedirExp pede a exportação com a senha do cenário e espera terminar.
func pedirExp(t *testing.T, c *client) map[string]any {
	t.Helper()
	r := c.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"})
	expect(t, r, 200)
	return esperarExportacao(t, c, r.M()["id"].(string))
}

// semEspaco tira a dependência do espaço livre do disco da máquina de teste.
func semEspaco(h *harness) {
	h.app.Exportacao.SimularEspaco(func(string) (int64, error) { return 1 << 50, nil }, 0)
}

func TestExportacaoEmpresaCompleta(t *testing.T) {
	h := setup(t)
	semEspaco(h)
	a := semearExp(t, h, "Exporta Alfa")
	b := semearExp(t, h, "Exporta Beta")
	ctx := context.Background()

	// A senha errada não gera nada.
	r := a.adm.do("POST", rotaExp, map[string]any{"senha": "errada-errada"})
	expect(t, r, 422)
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM exportacoes_empresa WHERE tenant_id = $1`, a.c.tenant).Scan(&n)
	if n != 0 {
		t.Fatalf("a senha errada criou %d pedido(s)", n)
	}

	exp := pedirExp(t, a.adm)
	id := exp["id"].(string)
	if exp["status"] != "pronta" || exp["disponivel"] != true || exp["bytes"].(float64) <= 0 || len(exp["sha256"].(string)) != 64 || exp["nome_arquivo"] == "" {
		t.Fatalf("exportação pronta: %v", exp)
	}
	expira, _ := time.Parse(time.RFC3339, exp["expira_em"].(string))
	if d := time.Until(expira); d < 6*24*time.Hour+20*time.Hour || d > 7*24*time.Hour+time.Minute {
		t.Errorf("o link devia valer 7 dias: %v", d)
	}

	// o download exige reconfirmar a senha e vale por um link de uso único
	expect(t, a.adm.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "errada-errada"}), 422)
	rl := a.adm.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "senha-forte-123"})
	expect(t, rl, 200)
	link := rl.M()["url"].(string)
	dl := h.anon().do("GET", link, nil)
	expect(t, dl, 200)
	expect(t, h.anon().do("GET", link, nil), 404)                     // uso único
	expect(t, h.anon().do("GET", link[:len(link)-3]+"abc", nil), 404) // assinatura adulterada
	soma := sha256.Sum256(dl.Body)
	if hex.EncodeToString(soma[:]) != exp["sha256"] {
		t.Errorf("a impressão SHA-256 não confere com o arquivo baixado")
	}
	arq := abrirZIP(t, dl.Body)

	for _, f := range []string{"LEIAME.txt", "cadastros/clientes.csv", "cadastros/fornecedores.csv", "cadastros/transportadoras.csv", "cadastros/enderecos.csv", "cadastros/contatos.csv", "cadastros/dados-completos.csv", "itens/dados-completos.csv",
		"itens/produtos.csv", "itens/servicos.csv", "vendas/pedidos.csv", "vendas/pedido-itens.csv", "vendas/pedido-parcelas.csv", "financeiro/lancamentos.csv", "financeiro/baixas.csv",
		"estoque/saldos.csv", "estoque/movimentos.csv", "notas/indice-notas.csv", "anexos/anexos.csv"} {
		if _, ok := arq[f]; !ok {
			t.Errorf("faltou %s no ZIP: %v", f, nomesZIP(arq))
		}
	}
	// dados da empresa A: cadastro, venda, financeiro, notas (com o XML) e anexo
	if !strings.Contains(arq["cadastros/clientes.csv"], a.marcaCliente) || !strings.Contains(arq["vendas/pedidos.csv"], a.marcaCliente) {
		t.Errorf("o cliente da empresa não saiu")
	}
	if !strings.Contains(arq["financeiro/lancamentos.csv"], a.descLancamento) || !strings.Contains(arq["financeiro/baixas.csv"], "1500,50") {
		t.Errorf("o financeiro não saiu: %s", arq["financeiro/lancamentos.csv"])
	}
	if !strings.Contains(arq["vendas/pedido-itens.csv"], "Arroz 5 kg") || !strings.Contains(arq["estoque/saldos.csv"], "Arroz 5 kg") {
		t.Errorf("itens e estoque: %s", arq["vendas/pedido-itens.csv"])
	}
	if arq["notas/nfe-emitidas/"+a.c.chaveNFeA+".xml"] == "" || !strings.Contains(arq["notas/indice-notas.csv"], a.c.chaveNFeA) || arq["notas/nfe-emitidas/"+a.c.chaveNFeB+".xml"] == "" {
		t.Errorf("os XML das notas não saíram: %v", nomesZIP(arq))
	}
	achouAnexo := false
	for nome, conteudo := range arq {
		if strings.HasPrefix(nome, "anexos/cliente/") && conteudo == a.marcaAnexo {
			achouAnexo = true
		}
	}
	if !achouAnexo || !strings.Contains(arq["anexos/anexos.csv"], "contrato.txt") {
		t.Errorf("o anexo não saiu: %v", nomesZIP(arq))
	}

	// dados brutos: toda tabela com registros, o índice de todas e nada de segredo
	for _, f := range []string{"dados-brutos/indice-tabelas.csv", "dados-brutos/colunas-omitidas.csv", "dados-brutos/pessoas.csv", "dados-brutos/users.csv", "dados-brutos/pedidos.csv", "dados-brutos/lancamentos.csv", "dados-brutos/audit_log.csv"} {
		if _, ok := arq[f]; !ok {
			t.Errorf("faltou %s no ZIP: %v", f, nomesZIP(arq))
		}
	}
	if !strings.Contains(arq["dados-brutos/pessoas.csv"], a.marcaCliente) {
		t.Errorf("o cliente não saiu nos dados brutos")
	}
	if strings.Contains(arq["dados-brutos/users.csv"], "senha_hash") || !strings.Contains(arq["dados-brutos/users.csv"], a.email) {
		t.Errorf("usuários nos dados brutos: %.200s", arq["dados-brutos/users.csv"])
	}
	for _, excluida := range []string{"refresh_tokens", "api_keys", "oauth_tokens", "exportacoes_empresa", "usuario_2fa"} {
		if _, ok := arq["dados-brutos/"+excluida+".csv"]; ok {
			t.Errorf("a tabela %s não pode sair", excluida)
		}
		if !strings.Contains(arq["dados-brutos/indice-tabelas.csv"], excluida+";não exportada;") {
			t.Errorf("o índice não diz que %s ficou de fora", excluida)
		}
	}
	if !strings.Contains(arq["dados-brutos/colunas-omitidas.csv"], "users;senha_hash;") || !strings.Contains(arq["dados-brutos/colunas-omitidas.csv"], "pedidos;token;") {
		t.Errorf("colunas omitidas: %s", arq["dados-brutos/colunas-omitidas.csv"])
	}

	// só os dados da empresa A: nada da B
	for nome, conteudo := range arq {
		for _, alheio := range []string{b.marcaCliente, b.marcaAnexo, b.descLancamento, b.c.chaveNFeA, b.c.chaveNFeB} {
			if strings.Contains(conteudo, alheio) {
				t.Errorf("%s leva dado da outra empresa (%q)", nome, alheio)
			}
		}
	}
	// nenhum segredo
	for nome, conteudo := range arq {
		for _, s := range []string{a.chaveAPI, "senha-forte-123", a.tokenPedido, "$argon2"} {
			if strings.Contains(conteudo, s) {
				t.Errorf("%s leva um segredo (%.12s…)", nome, s)
			}
		}
		if strings.HasSuffix(nome, ".csv") {
			cab, _, _ := strings.Cut(strings.TrimPrefix(conteudo, "\xEF\xBB\xBF"), "\n")
			tabela := strings.TrimSuffix(strings.TrimPrefix(nome, "dados-brutos/"), ".csv")
			for _, col := range strings.Split(cab, ";") {
				col = strings.Trim(col, `"`)
				if _, liberada := exportacao.ColunasLiberadas[tabela][col]; segredo.Sensivel(col) && !(strings.HasPrefix(nome, "dados-brutos/") && liberada) {
					t.Errorf("%s: a coluna %s parece segredo", nome, col)
				}
			}
		}
	}
	// o LEIAME descreve toda coluna de todo CSV
	leiame := arq["LEIAME.txt"]
	if strings.Contains(leiame, "(sem descrição)") {
		t.Errorf("coluna sem descrição no LEIAME")
	}
	for nome, conteudo := range arq {
		if !strings.HasSuffix(nome, ".csv") {
			continue
		}
		if !strings.Contains(leiame, "\n"+nome+" — ") {
			t.Errorf("o LEIAME não cita %s", nome)
		}
		cab, _, _ := strings.Cut(strings.TrimPrefix(conteudo, "\xEF\xBB\xBF"), "\n")
		for _, col := range strings.Split(strings.TrimSpace(cab), ";") {
			if !strings.Contains(leiame, "  - "+strings.Trim(col, `"`)+": ") {
				t.Errorf("o LEIAME não descreve a coluna %q de %s", col, nome)
			}
		}
	}

	// o aviso: sino (evento) e e-mail sem o arquivo
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'exportacao_empresa.pronta'`, a.c.tenant).Scan(&n)
	if n != 1 {
		t.Errorf("eventos «pronta»: %d", n)
	}
	ms := emailsPara(h, a.email, "Exportação dos dados da empresa pronta")
	if len(ms) != 1 || len(ms[0].Anexos) != 0 || !strings.Contains(ms[0].Corpo, "/configuracoes/seguranca") || strings.Contains(ms[0].Corpo, id) {
		t.Errorf("e-mail: %+v", ms)
	}
	// a exportação fica «pronta» antes de o aviso gravar o resultado do e-mail: espera o estado final em vez de ler o de antes
	dbtest.Esperar(t, func() bool {
		r := a.adm.do("GET", rotaExp+"/"+id, nil)
		expect(t, r, 200)
		exp = r.M()
		return exp["email_status"] != ""
	}, 15*time.Second, func() string { return "o estado do e-mail não foi gravado" }, 100*time.Millisecond)
	if exp["email_status"] != "enviado" {
		t.Errorf("e-mail_status: %v", exp["email_status"])
	}

	// os administradores recebem o alerta de segurança do pedido e do download
	for _, tipo := range []string{"exportacao_empresa_pedida", "exportacao_empresa_baixada"} {
		h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM seguranca_alertas WHERE tenant_id = $1 AND tipo = $2`, a.c.tenant, tipo).Scan(&n)
		if n != 1 {
			t.Errorf("alerta %s: %d", tipo, n)
		}
	}
	if !strings.Contains(arq["cadastros/dados-completos.csv"], a.marcaCliente) || !strings.Contains(arq["itens/dados-completos.csv"], "Arroz 5 kg") {
		t.Errorf("os arquivos «dados-completos» não saíram")
	}

	// um pedido por dia
	r = a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"})
	expect(t, r, 429)
	var sit map[string]any
	a.adm.do("GET", rotaExp, nil).JSON(&sit)
	if sit["pode_pedir_em"] == nil || len(sit["exportacoes"].([]any)) != 1 || sit["dias_validos"] != 7.0 {
		t.Errorf("situação: %v", sit)
	}

	// o link de uso único vale poucos minutos
	rl = a.adm.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "senha-forte-123"})
	expect(t, rl, 200)
	h.db.Sys.Exec(ctx, `UPDATE exportacoes_empresa SET download_ate = now() - interval '1 second' WHERE id = $1`, id)
	expect(t, h.anon().do("GET", rl.M()["url"].(string), nil), 404)

	// o prazo vence em 7 dias: depois disso o download é recusado e a rotina apaga o arquivo
	if _, err := h.db.Sys.Exec(ctx, `UPDATE exportacoes_empresa SET expira_em = now() - interval '1 minute' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.adm.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "senha-forte-123"}), 409)
	r = a.adm.do("GET", rotaExp+"/"+id, nil)
	if r.M()["status"] != "expirada" || r.M()["disponivel"] != false {
		t.Errorf("expirada: %v", r.M())
	}
	if err := h.app.Exportacao.Limpar(ctx); err != nil {
		t.Fatal(err)
	}
	var status, chave string
	h.db.Sys.QueryRow(ctx, `SELECT status, arquivo FROM exportacoes_empresa WHERE id = $1`, id).Scan(&status, &chave)
	if status != "expirada" || chave != "" {
		t.Errorf("depois da limpeza: %s %q", status, chave)
	}
	// com o pedido de ontem, a empresa pode pedir de novo
	h.db.Sys.Exec(ctx, `UPDATE exportacoes_empresa SET created_at = now() - interval '25 hours' WHERE id = $1`, id)
	novo := pedirExp(t, a.adm)
	if novo["status"] != "pronta" || novo["id"] == id {
		t.Errorf("novo pedido: %v", novo)
	}
}

func TestExportacaoEmpresaPermissoes(t *testing.T) {
	h := setup(t)
	semEspaco(h)
	a := semearExp(t, h, "Exporta Perm")
	// quem não é administrador, mesmo com muitas permissões
	gerente := usuarioComLojas(t, h, a.adm, "Gerente Exporta", []string{"cadastros.*", "itens.*", "vendas.*", "financeiro.*", "config.seguranca", "config.gerais"}, []string{a.c.x.lojaA})
	for _, c := range []*client{gerente, h.anon()} {
		want := 403
		if c.token == "" {
			want = 401
		}
		expect(t, c.do("POST", rotaExp, map[string]any{"senha": "senha-do-grupo-123"}), want)
		expect(t, c.do("GET", rotaExp, nil), want)
	}
	// chave de API de um administrador, mesmo com escopo cheio
	r := a.adm.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente total", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chaveCliente := &client{h: h, token: r.M()["chave"].(string)}
	// (SES-01: a API HTTP não aceita chave de API, nem de administrador: 401, antes do teste de permissão)
	expect(t, chaveCliente.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"}), 401)
	expect(t, chaveCliente.do("GET", rotaExp, nil), 401)
	// o administrador pede e o gerente não baixa
	exp := pedirExp(t, a.adm)
	expect(t, gerente.do("POST", rotaExp+"/"+exp["id"].(string)+"/baixar", map[string]any{"senha": "senha-do-grupo-123"}), 403)
	// outro administrador também não baixa o que não pediu
	adm2 := usuarioComLojas(t, h, a.adm, "Outro Admin Exporta", []string{"*"}, []string{a.c.x.lojaA})
	expect(t, adm2.do("POST", rotaExp+"/"+exp["id"].(string)+"/baixar", map[string]any{"senha": "senha-do-grupo-123"}), 403)
	// nenhuma ferramenta MCP exporta a empresa
	// mcp-sessao:ok usa a chave do cenário, a mesma cujo texto o teste confere que não vai para o ZIP
	s, err := mcpSession(t, h, a.chaveAPI)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ferramentas, err := s.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range ferramentas.Tools {
		// as ferramentas «contador_*exportacao*» são a exportação contábil do mês (CSV de lançamentos), não a cópia da empresa
		switch f.Name {
		case "contador_gerar_exportacao", "contador_gerar_exportacao_layout", "contador_salvar_config_exportacao", "contador_ver_config_exportacao":
			continue
		}
		if strings.Contains(f.Name, "exportacao") || strings.Contains(f.Name, "exportar_empresa") {
			t.Errorf("a ferramenta MCP %s não pode existir", f.Name)
		}
	}
}

func TestExportacaoEmpresaDuasEtapas(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	semEspaco(h)
	a := semearExp(t, h, "Exporta Dois")
	seg, _ := ligarDuasEtapas(t, h, a.adm)
	r := a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "codigo") {
		t.Errorf("devia pedir o código: %s", r.Body)
	}
	avancar(1)
	if r = a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123", "codigo": "000000"}); r.Status < 400 {
		t.Fatalf("código errado passou: %d %s", r.Status, r.Body)
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM exportacoes_empresa WHERE tenant_id = $1`, a.c.tenant).Scan(&n)
	if n != 0 {
		t.Fatalf("pedido criado sem reconfirmação: %d", n)
	}
	avancar(1)
	r = a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123", "codigo": codigoAgora(t, h, seg)})
	expect(t, r, 200)
	if exp := esperarExportacao(t, a.adm, r.M()["id"].(string)); exp["status"] != "pronta" {
		t.Errorf("com o código certo: %v", exp)
	}
}

func TestExportacaoEmpresaLimites(t *testing.T) {
	h := setup(t)
	semEspaco(h)
	a := semearExp(t, h, "Exporta Limite")
	ctx := context.Background()
	// um pedido por vez: um «gerando» recente trava o seguinte
	fantasma := uuid.NewString()
	var user string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1 LIMIT 1`, a.c.tenant).Scan(&user)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO exportacoes_empresa (id, tenant_id, solicitante_id, status, iniciado_em) VALUES ($1, $2, $3, 'gerando', now())`, fantasma, a.c.tenant, user); err != nil {
		t.Fatal(err)
	}
	r := a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"})
	expect(t, r, 409)
	// a rotina dá como falhado o que ficou «gerando» e morreu, e o que falhou não conta no limite do dia
	h.db.Sys.Exec(ctx, `UPDATE exportacoes_empresa SET created_at = now() - interval '2 hours', iniciado_em = now() - interval '2 hours', arquivo = 'exportacoes-empresa/orfao.zip' WHERE id = $1`, fantasma)
	if err := h.app.Exportacao.Limpar(ctx); err != nil {
		t.Fatal(err)
	}
	var status, chave string
	h.db.Sys.QueryRow(ctx, `SELECT status, arquivo FROM exportacoes_empresa WHERE id = $1`, fantasma).Scan(&status, &chave)
	if status != "falhou" || chave != "" {
		t.Fatalf("o pedido morto devia virar falhou e perder a chave do ZIP órfão: %s %q", status, chave)
	}
	// quem ainda espera na fila (a montagem nem começou) não é dado como morto, por mais velho que seja
	fila := uuid.NewString()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO exportacoes_empresa (id, tenant_id, solicitante_id, status, created_at) VALUES ($1, $2, $3, 'gerando', now() - interval '3 hours')`, fila, a.c.tenant, user); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Exportacao.Limpar(ctx); err != nil {
		t.Fatal(err)
	}
	h.db.Sys.QueryRow(ctx, `SELECT status FROM exportacoes_empresa WHERE id = $1`, fila).Scan(&status)
	if status != "gerando" {
		t.Fatalf("o pedido na fila não pode ser dado como morto: %s", status)
	}
	h.db.Sys.Exec(ctx, `DELETE FROM exportacoes_empresa WHERE id = $1`, fila)
	// teto de tamanho: o ZIP passa do limite, a exportação falha com a mensagem e avisa
	// capacidade do servidor: pouco espaço em disco e ZIP demais guardados recusam o pedido, sem criar nada
	h.app.Exportacao.SimularEspaco(func(string) (int64, error) { return 5 << 30, nil }, 20<<30)
	expect(t, a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"}), 409)
	semEspaco(h)
	h.app.Exportacao.LimitarGlobal(1)
	expect(t, a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"}), 409)
	h.app.Exportacao.LimitarGlobal(10 << 30)
	h.app.Exportacao.LimitarTamanho(2048)
	r = a.adm.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"})
	expect(t, r, 200)
	falhou := esperarExportacao(t, a.adm, r.M()["id"].(string))
	if falhou["status"] != "falhou" || !strings.Contains(fmt.Sprint(falhou["erro"]), "limite") {
		t.Fatalf("estouro do teto: %v", falhou)
	}
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'exportacao_empresa.falhou'`, a.c.tenant).Scan(&n)
	if n != 1 {
		t.Errorf("eventos «falhou»: %d", n)
	}
	h.app.Exportacao.LimitarTamanho(1 << 30)
	if exp := pedirExp(t, a.adm); exp["status"] != "pronta" {
		t.Errorf("depois da falha pode pedir de novo: %v", exp)
	}
}

func TestIsolamentoExportacaoEmpresa(t *testing.T) {
	h := setup(t)
	semEspaco(h)
	a := semearExp(t, h, "Exporta Iso A")
	b := semearExp(t, h, "Exporta Iso B")
	exp := pedirExp(t, a.adm)
	id := exp["id"].(string)
	expect(t, b.adm.do("GET", rotaExp+"/"+id, nil), 404)
	expect(t, b.adm.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "senha-forte-123"}), 404)
	var sit map[string]any
	b.adm.do("GET", rotaExp, nil).JSON(&sit)
	if len(sit["exportacoes"].([]any)) != 0 || sit["pode_pedir_em"] != nil {
		t.Errorf("a B viu a exportação da A: %v", sit)
	}
	// RLS: o papel da aplicação, sem empresa, não enxerga nada
	for _, tabela := range []string{"exportacoes_empresa"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem empresa", tabela, n)
		}
	}
}

// H1: o código enviado por WhatsApp ou e-mail, ligado como segundo fator, também reconfirma o pedido.
func TestExportacaoEmpresaCodigoEnviado(t *testing.T) {
	h := setup(t)
	semEspaco(h)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Exporta Codigo")
	ultimo := func() string {
		ms := mensagensPara(h, email)
		for i := len(ms) - 1; i >= 0; i-- {
			if cod := codigoDoEmail(ms[i]); cod != "" {
				return cod
			}
		}
		return ""
	}
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": ultimo()}), 204)

	r := c.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123"})
	expect(t, r, 422) // com o código ligado, a senha sozinha não basta
	if !strings.Contains(string(r.Body), "codigo") {
		t.Errorf("devia pedir o código: %s", r.Body)
	}
	if r = c.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123", "codigo": "000000", "metodo": "enviado"}); r.Status < 400 {
		t.Fatalf("código errado passou: %d %s", r.Status, r.Body)
	}
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	r = c.do("POST", rotaExp, map[string]any{"senha": "senha-forte-123", "codigo": ultimo(), "metodo": "enviado"})
	expect(t, r, 200)
	id := r.M()["id"].(string)
	if exp := esperarExportacao(t, c, id); exp["status"] != "pronta" {
		t.Fatalf("com o código enviado: %v", exp)
	}
	// o download pede o código de novo
	avancar(61 * time.Second)
	expect(t, c.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "senha-forte-123"}), 422)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, c.do("POST", rotaExp+"/"+id+"/baixar", map[string]any{"senha": "senha-forte-123", "codigo": ultimo(), "metodo": "enviado"}), 200)
}

// M4: toda coluna das tabelas dos arquivos escolhidos sai num deles, ou em dados-brutos/ (cobertura de todas as tabelas), ou está na lista
// revisada de exclusões com o motivo. A coluna que o dump bruto omite (segredo pelo nome, binária) de uma dessas tabelas precisa de revisão.
func TestExportacaoEmpresaCobreOEsquema(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	saem := exportacao.ColunasExportadas()
	for _, tabela := range exportacao.TabelasDaCobertura {
		rows, err := h.db.Sys.Query(ctx, `SELECT column_name, udt_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1`, tabela)
		if err != nil {
			t.Fatal(err)
		}
		reais := map[string]string{}
		for rows.Next() {
			var c, tipo string
			rows.Scan(&c, &tipo)
			reais[c] = tipo
		}
		rows.Close()
		if len(reais) == 0 {
			t.Fatalf("tabela %s não existe", tabela)
		}
		saiu := map[string]bool{}
		for _, c := range saem[tabela] {
			saiu[c] = true
			if _, ok := reais[c]; !ok {
				t.Errorf("%s.%s: o arquivo lê uma coluna que não existe", tabela, c)
			}
		}
		for c, tipo := range reais {
			// udt_name é o nome interno do tipo (bytea e tsvector coincidem com o format_type)
			if !saiu[c] && exportacao.MotivoOmissao(tabela, c, tipo) != "" && exportacao.MotivoDeExclusao(tabela, c) == "" {
				t.Errorf("%s.%s: a coluna não sai nem nos arquivos escolhidos nem em dados-brutos/ (%s) e não está na lista revisada de exclusões (api/internal/exportacao/cobertura.go)", tabela, c, exportacao.MotivoOmissao(tabela, c, tipo))
			}
		}
		for c := range exportacao.ExclusoesRevisadas[tabela] {
			if _, ok := reais[c]; !ok {
				t.Errorf("%s.%s: exclusão de uma coluna que não existe mais", tabela, c)
			}
		}
	}
}

// Toda tabela com tenant_id da empresa sai em dados-brutos/ ou está em TabelasExcluidas com o motivo: tabela nova entra sozinha, e as listas
// revisadas não podem apontar para o que não existe mais.
func TestExportacaoEmpresaCobreTodasAsTabelas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	rows, err := h.db.Sys.Query(ctx, exportacao.CatalogoSQL)
	if err != nil {
		t.Fatal(err)
	}
	var linhas []exportacao.LinhaCatalogo
	tabelas := map[string]map[string]bool{}
	for rows.Next() {
		var l exportacao.LinhaCatalogo
		if err := rows.Scan(&l.Tabela, &l.Coluna, &l.Tipo); err != nil {
			t.Fatal(err)
		}
		linhas = append(linhas, l)
		if tabelas[l.Tabela] == nil {
			tabelas[l.Tabela] = map[string]bool{}
		}
		tabelas[l.Tabela][l.Coluna] = true
	}
	rows.Close()
	if len(tabelas) < 300 {
		t.Fatalf("esperava mais de 300 tabelas com tenant_id, achei %d", len(tabelas))
	}
	plano := exportacao.PlanejarBrutas(linhas)
	if len(plano.Exportadas)+len(plano.Excluidas) != len(tabelas) {
		t.Errorf("tabelas perdidas no plano: %d saem + %d excluídas, mas o banco tem %d", len(plano.Exportadas), len(plano.Excluidas), len(tabelas))
	}
	for tb, motivo := range exportacao.TabelasExcluidas {
		if tabelas[tb] == nil {
			t.Errorf("TabelasExcluidas: %q não existe (ou não tem tenant_id) — tire da lista", tb)
		}
		if strings.TrimSpace(motivo) == "" {
			t.Errorf("TabelasExcluidas: %q sem motivo", tb)
		}
	}
	for _, lista := range []map[string]map[string]string{exportacao.ColunasLiberadas, exportacao.ColunasOmitidas} {
		for tb, cols := range lista {
			for c := range cols {
				if !tabelas[tb][c] {
					t.Errorf("%s.%s: a revisão aponta para uma coluna que não existe — tire da lista", tb, c)
				}
			}
		}
	}
	// nenhuma tabela de negócio pode sair sem a coluna do que a identifica, e nenhum nome de segredo escapa da omissão
	for _, tb := range plano.Exportadas {
		if len(tb.Colunas) == 0 {
			t.Errorf("%s: todas as colunas foram omitidas; ou a tabela é um segredo (TabelasExcluidas) ou falta liberar colunas", tb.Nome)
		}
		for _, c := range tb.Colunas {
			if _, lib := exportacao.ColunasLiberadas[tb.Nome][c.Nome]; !lib && segredo.Sensivel(c.Nome) {
				t.Errorf("%s.%s: nome de segredo sairia no ZIP", tb.Nome, c.Nome)
			}
		}
	}
}
