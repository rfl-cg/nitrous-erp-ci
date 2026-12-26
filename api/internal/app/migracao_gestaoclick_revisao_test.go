package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/migracao"
	"nitrous/api/internal/platform/db/dbtest"
)

// gestaoclick-63, achados da revisão: nada é perdido por causa de um campo, cada loja vende pelo preço dela, o mapa de lojas é
// obrigatório, cadastros repetidos e registros editados no Nitrous seguem regras conhecidas e a prévia roda em segundo plano.
// Os dados são inventados.

// relatorioDe é o CSV de erros e avisos da execução.
func (k *cenarioGC) relatorioDe(t *testing.T, x map[string]any) string {
	t.Helper()
	r := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/relatorio", nil)
	expect(t, r, 200)
	return string(r.Body)
}

func (k *cenarioGC) checar(t *testing.T, sql string, quer int, args ...any) {
	t.Helper()
	if n := k.contar(t, sql, args...); n != quer {
		t.Fatalf("%s %v: %d, esperava %d", sql, args, n, quer)
	}
}

func (k *cenarioGC) idDe(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var id string
	if err := k.h.db.Sys.QueryRow(t.Context(), sql, append([]any{k.tenant}, args...)...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func contaGC(id, cliente, valor string, dias int) map[string]any {
	return map[string]any{"id": id, "codigo": "R" + id, "descricao": "Venda a prazo", "valor_total": valor, "cliente_id": cliente, "liquidado": "0",
		"data_vencimento": diaRelogio(dias), "loja_id": "10"}
}

func TestMigracaoGCRevisaoCampoForaDoPadraoNaoPerdeNinguem(t *testing.T) {
	k := novoCenarioGC(t, "GC Campos")
	longo := strings.Repeat("Comercial Muito Comprida ", 12)
	k.f.set("clientes",
		map[string]any{"id": "101", "tipo_pessoa": "PF", "nome": "Cliente Três Fones", "ativo": "1", "telefone": "(75) 99999-0001 / (75) 99999-0002 / (75) 99999-0003"},
		map[string]any{"id": "102", "tipo_pessoa": "PF", "nome": "Cliente Dado Ruim", "ativo": "1", "cpf": "111.111.111-11", "email": "um@nitrous.test / dois@nitrous.test"},
		map[string]any{"id": "103", "tipo_pessoa": "PF", "nome": longo, "ativo": "1",
			"enderecos": []any{map[string]any{"endereco": map[string]any{"cep": "123", "estado": "Bahia", "logradouro": strings.Repeat("Rua ", 80)}}}},
		map[string]any{"id": "104", "tipo_pessoa": "PF", "nome": "", "ativo": "1"})
	k.f.set("fornecedores", map[string]any{"id": "201", "tipo_pessoa": "PJ", "nome": "Fornecedor Dois Fones", "cnpj": "11222333000181", "ativo": "1",
		"telefone": "(75) 3221-0001; (75) 3221-0002", "celular": "(75) 98888-0001"})
	k.f.set("funcionarios", map[string]any{"id": "7", "nome": "Vendedor Dois Fones", "telefone": "(75) 99999-0004 e (75) 99999-0005"})
	produto := map[string]any{"id": "600", "nome": longo, "codigo_interno": "RUIM1", "codigo_barra": "7890000000018", "movimenta_estoque": "1", "ativo": "1",
		"valor_custo": "abc", "valor_venda": "3.0000", "fiscal": map[string]any{"ncm": "1234567"}}
	k.f.set("produtos?loja_id=10", produto)
	k.f.set("produtos?loja_id=20")
	k.f.set("recebimentos?loja_id=10?liquidado=ab", contaGC("1", "101", "100.00", 5), contaGC("2", "999", "70.00", 5))
	k.f.set("pagamentos?loja_id=10?liquidado=ab")
	k.conectar(t)

	x := k.rodarCom(t, []string{"clientes", "fornecedores", "funcionarios", "produtos"}, nil)
	concluiu(t, x)
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`, 4)
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND telefone = '(75) 99999-0001' AND celular = '(75) 99999-0002' AND observacoes LIKE '%99999-0003%'`, 1)
	// o que não serve no campo vai para as observações
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND nome = 'Cliente Dado Ruim' AND email = 'um@nitrous.test' AND coalesce(documento,'') = ''
		AND observacoes LIKE '%111.111.111-11%' AND observacoes LIKE '%dois@nitrous.test%'`, 1)
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND nome LIKE 'Sem nome (104%'`, 1)
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'fornecedor' AND telefone = '(75) 3221-0001' AND celular = '(75) 98888-0001' AND observacoes LIKE '%3221-0002%'`, 1)
	k.checar(t, `SELECT count(*) FROM funcionarios WHERE tenant_id = $1 AND nome = 'Vendedor Dois Fones' AND telefone = '(75) 99999-0004' AND celular1 = '(75) 99999-0005'`, 1)
	k.checar(t, `SELECT count(*) FROM itens WHERE tenant_id = $1 AND codigo = 'RUIM1' AND coalesce(codigo_barras,'') = '' AND coalesce(ncm,'') = '' AND descricao LIKE '%7890000000018%'`, 1)
	rel := k.relatorioDe(t, x)
	for _, trecho := range []string{"Mais de um telefone", "CPF/CNPJ inválido", "campo de e-mail", "Código de barras", "NCM"} {
		if !strings.Contains(rel, trecho) {
			t.Fatalf("o relatório deveria citar %q: %s", trecho, rel)
		}
	}

	// a conta de quem tinha três telefones entra; a de quem não veio aparece com número, vencimento e valor
	y := k.rodarCom(t, []string{"contas_receber"}, nil)
	if y["status"] != "concluida" || y["qtd_erros"].(float64) != 1 {
		t.Fatalf("contas: %v", y)
	}
	k.checar(t, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1`, 1)
	rel = k.relatorioDe(t, y)
	for _, trecho := range []string{"conta 2 no GestãoClick", diaRelogio(5), "70.00"} {
		if !strings.Contains(rel, trecho) {
			t.Fatalf("a conta sem cadastro deveria ser listada com %q: %s", trecho, rel)
		}
	}
}

func TestMigracaoGCRevisaoCadaLojaVendePeloPrecoDela(t *testing.T) {
	k := novoCenarioGC(t, "GC Preço da Loja")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	item := func(codigo string) string {
		return k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = $2 AND deleted_at IS NULL`, codigo)
	}
	preco := func(id, loja string) string {
		r := k.c.do("GET", "/v1/precos/resolver?item_id="+id+"&loja_id="+loja, nil)
		expect(t, r, 200)
		return r.M()["valor"].(string)
	}
	conferir := func() {
		t.Helper()
		for _, c := range []struct{ codigo, loja, quer string }{
			{"REF01", k.lojaA, "30.00"}, {"REF01", k.lojaB, "32.00"}, // em comum, preço diferente
			{"KIT01", k.lojaA, "9.00"}, {"KIT01", k.lojaB, "9.00"}, // em comum, mesmo preço
			{"AGUA1", k.lojaA, "3.00"}, {"GC-500", k.lojaB, "1.00"}, // só de uma loja
		} {
			if v := preco(item(c.codigo), c.loja); v != c.quer {
				t.Fatalf("%s: %s, esperava %s (loja %s)", c.codigo, v, c.quer, c.loja)
			}
		}
	}
	conferir()

	// a linha do pedido de quem está na RDM já vem com o preço da RDM como padrão
	me := k.c.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	email := me.M()["email"].(string)
	login := k.h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, login, 200)
	rf := k.h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": login.M()["refresh_token"], "loja_id": k.lojaB})
	expect(t, rf, 200)
	naRDM := &client{h: k.h, token: rf.M()["access_token"].(string)}
	var linha struct {
		Precos []struct {
			Nome   string `json:"nome"`
			Padrao bool   `json:"padrao"`
			Valor  string `json:"valor"`
		} `json:"precos"`
	}
	r := naRDM.do("GET", "/v1/vendas/item/"+item("REF01"), nil)
	expect(t, r, 200)
	r.JSON(&linha)
	if len(linha.Precos) == 0 || !linha.Precos[0].Padrao || linha.Precos[0].Valor != "32.00" || linha.Precos[0].Nome != "ATACADO - RDM" {
		t.Fatalf("linha do pedido na RDM: %s", r.Body)
	}

	// produto criado no Nitrous depois da migração não sai pelo custo na RDM
	un := k.idDe(t, `SELECT unidade_id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	padrao := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND padrao`)
	novo := k.c.do("POST", "/v1/produtos", produto(base{loja: k.lojaA, un: un}, "Produto Novo", map[string]any{"codigo": "NOVO1",
		"lojas": []map[string]any{{"loja_id": k.lojaA}, {"loja_id": k.lojaB}}, "precos": []map[string]any{{"tabela_id": padrao, "valor": "15.00"}}}))
	expect(t, novo, 201)
	for _, loja := range []string{k.lojaA, k.lojaB} {
		if v := preco(novo.M()["id"].(string), loja); v != "15.00" {
			t.Fatalf("produto novo na loja %s: %s", loja, v)
		}
	}

	naoGravouDeNovo(t, k.rodarCom(t, []string{"produtos"}, nil))
	conferir()
}

func TestMigracaoGCRevisaoExigeMapaDeLojas(t *testing.T) {
	k := novoCenarioGC(t, "GC Sem Mapa")
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil), 200)
	for _, recurso := range []string{"produtos", "estoque"} {
		r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": []string{recurso}})
		if r.Status != 422 || !strings.Contains(string(r.Body), "Ligue cada loja do GestãoClick") {
			t.Fatalf("%s sem mapa: %d %s", recurso, r.Status, r.Body)
		}
	}
	// pelo MCP o pedido passa por uma pessoa, e o serviço recusa do mesmo jeito
	ag, _ := novoAgente(t, k.h, k.c, "Agente da migração")
	if _, motivo := aprovada(t, k.c, ag, "iniciar_migracao_gestaoclick_api", map[string]any{"recursos": []string{"produtos"}}); !strings.Contains(motivo, "Ligue cada loja") {
		t.Fatalf("MCP sem mapa: %q", motivo)
	}
	k.checar(t, `SELECT count(*) FROM migracao_gc_execucoes WHERE tenant_id = $1`, 0)
	// quem não depende de loja continua indo sem mapa
	concluiu(t, k.rodarCom(t, []string{"fornecedores"}, nil))
}

func TestMigracaoGCRevisaoCorteDe90DiasEValorZero(t *testing.T) {
	k := novoCenarioGC(t, "GC Corte")
	k.f.set("recebimentos?loja_id=10?liquidado=ab", contaGC("1", "101", "100.00", -90), contaGC("2", "101", "100.00", -91), contaGC("3", "101", "0.00", -1))
	k.f.set("pagamentos?loja_id=10?liquidado=ab")
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"clientes"}, nil))
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"contas_receber"}})
	expect(t, r, 200)
	var pv struct {
		Contas struct {
			Desde  string `json:"desde"`
			Resumo []struct {
				Entram      int `json:"entram"`
				SoHistorico int `json:"so_historico"`
			} `json:"resumo"`
		} `json:"contas"`
		Avisos []string `json:"avisos"`
	}
	r.JSON(&pv)
	if pv.Contas.Desde != diaRelogio(-90) || len(pv.Contas.Resumo) != 1 || pv.Contas.Resumo[0].Entram != 1 || pv.Contas.Resumo[0].SoHistorico != 1 ||
		!strings.Contains(strings.Join(pv.Avisos, " "), "1 conta(s) com valor zero") {
		t.Fatalf("prévia: %s", r.Body)
	}
	x := k.rodarCom(t, []string{"contas_receber"}, nil)
	concluiu(t, x)
	if p := progressoDe(x, "contas_receber"); p["criados"].(float64) != 1 || p["historico"].(float64) != 1 || p["ignorados"].(float64) != 1 {
		t.Fatalf("contas: %v", p)
	}
	// a que venceu exatamente 90 dias antes entra em aberto
	k.checar(t, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND vencimento = $2::date`, 1, diaRelogio(-90))
	k.checar(t, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1`, 1)
	k.checar(t, `SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'receber_aberto' AND data = $2::date`, 1, diaRelogio(-91))
	if rel := k.relatorioDe(t, x); !strings.Contains(rel, "valor zero") {
		t.Fatalf("o relatório deveria dizer por que a conta não entrou: %s", rel)
	}
}

func TestMigracaoGCRevisaoCadastrosRepetidos(t *testing.T) {
	k := novoCenarioGC(t, "GC Repetidos")
	cliente := func(id, nome, chave, doc, ativo, limite string) map[string]any {
		tipo := "PF"
		if chave == "cnpj" {
			tipo = "PJ"
		}
		return map[string]any{"id": id, "tipo_pessoa": tipo, "nome": nome, chave: doc, "ativo": ativo, "limite_credito": limite}
	}
	k.f.set("clientes",
		cliente("101", "Ativo Primeiro", "cpf", "52998224725", "1", "500.00"), cliente("102", "Inativo Depois", "cpf", "529.982.247-25", "0", "100.00"),
		cliente("103", "Limite Menor", "cnpj", "11222333000181", "1", "300.00"), cliente("104", "Limite Maior", "cnpj", "11222333000181", "1", "1000.00"),
		cliente("105", "Inativo Primeiro", "cpf", "11144477735", "0", "50.00"), cliente("106", "Ativo Depois", "cpf", "11144477735", "1", "900.00"))
	k.conectar(t)
	// a prévia diz o que vai ser juntado, com os dois ids e os dois limites, sem gravar
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"clientes"}})
	expect(t, r, 200)
	for _, trecho := range []string{"id 101", "id 102", "limite 500.00", "limite 100.00", "id 103", "limite 1000.00"} {
		if !strings.Contains(string(r.Body), trecho) {
			t.Fatalf("a prévia deveria citar %q: %s", trecho, r.Body)
		}
	}
	x := k.rodarCom(t, []string{"clientes"}, nil)
	concluiu(t, x)
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`, 3)
	for doc, limite := range map[string]string{"52998224725": "500", "11222333000181": "300", "11144477735": "900"} {
		k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND regexp_replace(documento, '\D', '', 'g') = $2 AND ativo AND limite_credito = $3::numeric`, 1, doc, limite)
	}
	rel := k.relatorioDe(t, x)
	for _, trecho := range []string{"Os cadastros 101 e 102", "Os cadastros 103 e 104", "Os cadastros 105 e 106"} {
		if !strings.Contains(rel, trecho) {
			t.Fatalf("o relatório deveria citar %q: %s", trecho, rel)
		}
	}
	naoGravouDeNovo(t, k.rodarCom(t, []string{"clientes"}, nil))
}

func TestMigracaoGCRevisaoEditadoNoNitrousFicaComoEsta(t *testing.T) {
	k := novoCenarioGC(t, "GC Editado")
	cliente := func(id, nome, doc string) map[string]any {
		return map[string]any{"id": id, "tipo_pessoa": "PF", "nome": nome, "cpf": doc, "ativo": "1"}
	}
	k.f.set("clientes", cliente("101", "Um", "52998224725"), cliente("102", "Dois", "11144477735"), cliente("103", "Três", "39053344705"))
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"clientes", "produtos"}, nil))
	pessoa := func(doc string) string {
		return k.idDe(t, `SELECT id::text FROM pessoas WHERE tenant_id = $1 AND regexp_replace(documento, '\D', '', 'g') = $2`, doc)
	}
	// editado na tela, excluído na tela e produto mexido no Nitrous
	expect(t, k.c.do("PUT", "/v1/clientes/"+pessoa("52998224725"), map[string]any{"tipo_pessoa": "PF", "nome": "Um Editado Aqui", "documento": "52998224725"}), 200)
	expect(t, k.c.do("DELETE", "/v1/clientes/"+pessoa("39053344705"), nil), 204)
	if _, err := k.h.db.Sys.Exec(t.Context(), `UPDATE itens SET nome = 'Lata Editada Aqui', updated_at = now() WHERE tenant_id = $1 AND codigo = 'REF01'`, k.tenant); err != nil {
		t.Fatal(err)
	}
	// e o GestãoClick também mudou
	k.f.set("clientes", cliente("101", "Um Novo de Lá", "52998224725"), cliente("102", "Dois Novo de Lá", "11144477735"), cliente("103", "Três Novo de Lá", "39053344705"))
	for _, chave := range []string{"produtos?loja_id=10", "produtos?loja_id=20"} {
		k.f.dados[chave][0]["nome"] = "Lata Nova de Lá"
	}
	x := k.rodarCom(t, []string{"clientes", "produtos"}, nil)
	concluiu(t, x)
	nomes := func(quer map[string]int) {
		t.Helper()
		for nome, n := range quer {
			k.checar(t, `SELECT (SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND nome = $2 AND deleted_at IS NULL) + (SELECT count(*) FROM itens WHERE tenant_id = $1 AND nome = $2 AND deleted_at IS NULL)`, n, nome)
		}
	}
	nomes(map[string]int{"Um Editado Aqui": 1, "Um Novo de Lá": 0, "Dois Novo de Lá": 1, "Três Novo de Lá": 0, "Lata Editada Aqui": 1, "Lata Nova de Lá": 0})
	if rel := k.relatorioDe(t, x); !strings.Contains(rel, "Alterado ou excluído no Nitrous") {
		t.Fatalf("o relatório deveria avisar o que ficou como está: %s", rel)
	}
	// marcando «sobrescrever», o que foi editado volta a ser o do GestãoClick
	y := k.rodarCom(t, []string{"clientes", "produtos"}, map[string]any{"sobrescrever_editados": true})
	concluiu(t, y)
	nomes(map[string]int{"Um Editado Aqui": 0, "Um Novo de Lá": 1, "Lata Editada Aqui": 0, "Lata Nova de Lá": 1})
}

func TestMigracaoGCRevisaoEstoqueNaoPassaPorCimaDoNitrous(t *testing.T) {
	k := novoCenarioGC(t, "GC Estoque Movido")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	item := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	expect(t, k.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}), 201)
	x := k.rodarCom(t, []string{"estoque"}, nil)
	concluiu(t, x)
	// na loja do ajuste o saldo fica o do Nitrous; na outra entra o do GestãoClick
	k.checar(t, `SELECT count(*) FROM item_lojas WHERE tenant_id = $1 AND item_id = $2::uuid AND loja_id = $3::uuid AND atual = 1`, 1, item, k.lojaA)
	k.checar(t, `SELECT count(*) FROM item_lojas WHERE tenant_id = $1 AND item_id = $2::uuid AND loja_id = $3::uuid AND atual = 5`, 1, item, k.lojaB)
	if rel := k.relatorioDe(t, x); !strings.Contains(rel, "já teve movimento no Nitrous") {
		t.Fatalf("o relatório deveria avisar: %s", rel)
	}
}

func TestMigracaoGCRevisaoPreviaEmSegundoPlano(t *testing.T) {
	k := novoCenarioGC(t, "GC Prévia Longa")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	previa := func() map[string]any {
		t.Helper()
		r := k.c.do("GET", "/v1/migracao-gestaoclick/api/previa", nil)
		expect(t, r, 200)
		return r.M()
	}
	if p := previa(); p["status"] != "nenhuma" {
		t.Fatalf("sem prévia: %v", p)
	}
	migracao.EsperaDaPrevia = 50 * time.Millisecond
	t.Cleanup(func() { migracao.EsperaDaPrevia = 8 * time.Second })
	soltar := k.f.travarEm("relatorios/estoque?loja_id=20")
	t.Cleanup(soltar)
	// a leitura demora: a resposta não espera o fim
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"produtos", "estoque"}})
	expect(t, r, 200)
	if r.M()["status"] != "lendo" {
		t.Fatalf("prévia longa: %s", r.Body)
	}
	// quem recarrega a tela acha a prévia em andamento, com o que tinha escolhido
	p := previa()
	if p["status"] != "lendo" || len(p["escolha"].(map[string]any)["recursos"].([]any)) != 2 || len(p["progresso"].([]any)) != 2 {
		t.Fatalf("em andamento: %v", p)
	}
	soltar()
	dbtest.Esperar(t, func() bool { p = previa(); return p["status"] != "lendo" }, 60*time.Second, func() string { return "a prévia não terminou" })
	if p["status"] != "pronta" || len(p["recursos"].([]any)) != 2 {
		t.Fatalf("pronta: %v", p)
	}
	// ao começar a migração, a prévia guardada some
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	if p := previa(); p["status"] != "nenhuma" {
		t.Fatalf("depois de migrar: %v", p)
	}
	// falha na leitura: fica registrada com o motivo
	migracao.EsperaDaPrevia = 60 * time.Second
	k.f.falharEm("produtos?loja_id=10", 1)
	if r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"produtos"}}); r.Status == 200 {
		t.Fatalf("a falha deveria voltar como erro: %s", r.Body)
	}
	if p := previa(); p["status"] != "falhou" || p["mensagem"] == "" || p["mensagem"] == nil {
		t.Fatalf("falhou: %v", p)
	}
}

// A contagem também vale para agentes. Como a prévia, gasta a cota do GestãoClick: pede a permissão de migrar, então chave só de
// leitura é recusada. O produto das duas lojas conta uma vez e a credencial não aparece.
func TestMigracaoGCRevisaoContagemPeloMCP(t *testing.T) {
	k := novoCenarioGC(t, "GC Contagem MCP")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	args := map[string]any{"recursos": []string{"produtos"}}
	soLeitura, err := k.h.sessaoMCP(t, k.c, "mcp:read").CallTool(t.Context(), &mcp.CallToolParams{Name: "contar_migracao_gestaoclick_api", Arguments: args})
	if err != nil || !soLeitura.IsError {
		t.Fatalf("chave só de leitura não conta: %v %s", err, textoMCP(soLeitura))
	}
	ag, _ := novoAgente(t, k.h, k.c, "Agente da contagem")
	res := ag.chama("contar_migracao_gestaoclick_api", args)
	txt := textoMCP(res)
	if res.IsError || !strings.Contains(txt, `"recurso":"produtos"`) || !strings.Contains(txt, `"total":4`) || strings.Contains(txt, gcToken) || strings.Contains(txt, gcSegredo) {
		t.Fatalf("contagem: %s", txt)
	}
}

// «Sobrescrever» vale também para o que não mudou no GestãoClick, e a confirmação sabe quantos são.
func TestMigracaoGCRevisaoSobrescreverSemMudancaLa(t *testing.T) {
	k := novoCenarioGC(t, "GC Sobrescrever Igual")
	k.f.set("clientes", map[string]any{"id": "101", "tipo_pessoa": "PF", "nome": "Um", "cpf": "52998224725", "ativo": "1"})
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"clientes", "produtos"}, nil))
	editados := func() map[string]float64 {
		t.Helper()
		r := k.c.do("GET", "/v1/migracao-gestaoclick/api/contagens?so_editados=true&recursos=clientes,produtos", nil)
		expect(t, r, 200)
		out := map[string]float64{}
		for _, x := range r.M()["totais"].([]any) {
			m := x.(map[string]any)
			n, _ := m["editados_aqui"].(float64)
			out[m["recurso"].(string)] = n
		}
		return out
	}
	if e := editados(); e["clientes"] != 0 || e["produtos"] != 0 {
		t.Fatalf("nada foi editado ainda: %v", e)
	}
	pessoa := k.idDe(t, `SELECT id::text FROM pessoas WHERE tenant_id = $1 AND nome = 'Um'`)
	expect(t, k.c.do("PUT", "/v1/clientes/"+pessoa, map[string]any{"tipo_pessoa": "PF", "nome": "Um Editado Aqui", "documento": "52998224725"}), 200)
	lata := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01' AND deleted_at IS NULL`)
	execSys(t, k.h, `UPDATE item_precos SET valor = 99 WHERE item_id = $1`, lata)
	execSys(t, k.h, `UPDATE itens SET nome = 'Lata Editada Aqui', updated_at = now() WHERE id = $1`, lata)
	if e := editados(); e["clientes"] != 1 || e["produtos"] != 1 {
		t.Fatalf("editados: %v", e)
	}
	// sem a opção, fica como está; com ela, volta a ser o do GestãoClick, com o preço de cada loja
	naoGravouDeNovo(t, k.rodarCom(t, []string{"clientes", "produtos"}, nil))
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND nome = 'Um Editado Aqui'`, 1)
	concluiu(t, k.rodarCom(t, []string{"clientes", "produtos"}, map[string]any{"sobrescrever_editados": true}))
	k.checar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND nome = 'Um'`, 1)
	k.checar(t, `SELECT count(*) FROM itens WHERE tenant_id = $1 AND nome = 'Refrigerante Lata' AND deleted_at IS NULL`, 1)
	for loja, quer := range map[string]string{k.lojaA: "30.00", k.lojaB: "32.00"} {
		r := k.c.do("GET", "/v1/precos/resolver?item_id="+lata+"&loja_id="+loja, nil)
		expect(t, r, 200)
		igualPreco(t, "preço depois de sobrescrever", r.M()["valor"], quer)
	}
	if e := editados(); e["clientes"] != 0 || e["produtos"] != 0 {
		t.Fatalf("depois de sobrescrever: %v", e)
	}
}

// A prévia mostra quando o GestãoClick foi lido e vence em 24 horas.
func TestMigracaoGCRevisaoPreviaVence(t *testing.T) {
	k := novoCenarioGC(t, "GC Prévia Vence")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"produtos"}})
	expect(t, r, 200)
	if r.M()["status"] != "pronta" || r.M()["lida_em"] == nil {
		t.Fatalf("prévia: %s", r.Body)
	}
	execSys(t, k.h, `UPDATE migracao_gc_execucoes SET concluido_em = now() - interval '25 hours' WHERE tenant_id = $1`, k.tenant)
	r = k.c.do("GET", "/v1/migracao-gestaoclick/api/previa", nil)
	expect(t, r, 200)
	if r.M()["status"] != "vencida" || r.M()["lida_em"] == nil || strings.Contains(string(r.Body), "Refrigerante") {
		t.Fatalf("prévia vencida: %s", r.Body)
	}
}

// Número grande demais é um problema daquele registro, com aviso, e o produto entra mesmo assim.
func TestMigracaoGCRevisaoNumeroGrandeDemais(t *testing.T) {
	k := novoCenarioGC(t, "GC Número Grande")
	k.f.set("produtos?loja_id=10", map[string]any{"id": "700", "nome": "Saco Pesado", "codigo_interno": "PESO1", "movimenta_estoque": "1", "ativo": "1",
		"peso": "5000000000", "largura": "5000000000", "valor_custo": "99999999999.00", "valor_venda": "10.00"},
		map[string]any{"id": "701", "nome": "Saco Leve", "codigo_interno": "PESO2", "movimenta_estoque": "1", "ativo": "1", "valor_custo": "2.00", "valor_venda": "4.00"})
	k.f.set("produtos?loja_id=20")
	k.f.set("relatorios/estoque?loja_id=10", map[string]any{"produto_id": "700", "nome": "Saco Pesado", "estoque": "99999999999999", "valor_custo": "1"},
		map[string]any{"produto_id": "701", "nome": "Saco Leve", "estoque": "5", "estoque_minimo": "99999999999", "valor_custo": "99999999999999"})
	k.f.set("relatorios/estoque?loja_id=20")
	k.conectar(t)
	x := k.rodarCom(t, []string{"produtos"}, nil)
	concluiu(t, x)
	k.checar(t, `SELECT count(*) FROM itens WHERE tenant_id = $1 AND codigo = 'PESO1'`, 1)
	if rel := k.relatorioDe(t, x); !strings.Contains(rel, "não serve") {
		t.Fatalf("o relatório deveria avisar o número que não serve: %s", rel)
	}
	y := k.rodarCom(t, []string{"estoque"}, nil)
	if y["status"] != "concluida" || y["qtd_erros"].(float64) != 1 {
		t.Fatalf("estoque: %v", y)
	}
	rel := k.relatorioDe(t, y)
	for _, trecho := range []string{"o saldo não foi lançado", "Estoque mínimo ou máximo grande demais", "Custo grande demais no estoque"} {
		if !strings.Contains(rel, trecho) {
			t.Fatalf("o relatório deveria citar %q: %s", trecho, rel)
		}
	}
	// no outro produto o saldo entra, pelo custo do cadastro
	k.checar(t, `SELECT count(*) FROM estoque_movimentos m JOIN itens i ON i.id = m.item_id WHERE m.tenant_id = $1 AND i.codigo = 'PESO2' AND m.origem = 'migracao'`, 1)
}
