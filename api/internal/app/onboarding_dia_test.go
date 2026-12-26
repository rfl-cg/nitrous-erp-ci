package app_test

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal/notas"
)

// ONB-02: passos 6 a 9 do «Configurar o Nitrous»: sugestões por ramo, «feito» pelos dados, permissão de cada passo e o
// convite de funcionário pelo WhatsApp da empresa.

type onbSugestoes struct {
	Sugestoes struct {
		Formas       []string `json:"formas"`
		Grupos       []string `json:"grupos"`
		FormasPadrao bool     `json:"formas_padrao"`
	} `json:"sugestoes"`
}

func onbSug(t *testing.T, c *client) onbSugestoes {
	t.Helper()
	r := c.do("GET", "/v1/onboarding", nil)
	expect(t, r, 200)
	var s onbSugestoes
	r.JSON(&s)
	return s
}

func TestOnboardingSugestoesPorRamoEFormasPadrao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Ramo")
	if s := onbSug(t, a).Sugestoes; len(s.Formas) != 0 || len(s.Grupos) != 0 || !s.FormasPadrao {
		t.Fatalf("sem ramo nada é sugerido: %+v", s)
	}
	expect(t, a.do("PUT", "/v1/onboarding/segmentos", map[string]any{"segmentos": []string{"atacado"}}), 200)
	s := onbSug(t, a).Sugestoes
	if !slices.Contains(s.Formas, "boleto") || !slices.Contains(s.Formas, "transferencia") || !slices.Contains(s.Grupos, "supervisor_vendas") {
		t.Fatalf("atacado: %+v", s)
	}
	// experimentar os dados de exemplo não conta como «já usei uma forma», nem carregados nem depois de removidos
	for _, acao := range []string{"carregar", "remover"} {
		expect(t, a.do("POST", "/v1/dados-exemplo/"+acao, nil), 200)
		if !onbSug(t, a).Sugestoes.FormasPadrao {
			t.Fatalf("depois de %s os dados de exemplo, as formas seguem as de fábrica", acao)
		}
	}
	// sugerir não muda nada: as formas da empresa seguem como estavam, até alguém mexer
	var formas []map[string]any
	a.do("GET", "/v1/financeiro/formas-pagamento", nil).JSON(&formas)
	if len(formas) == 0 {
		t.Fatal("a empresa nova vem com formas de pagamento")
	}
	f := formas[0]
	corpo := map[string]any{"versao": f["atualizado_em"], "ativo": false}
	for _, k := range []string{"nome", "tipo", "disponivel_em", "confirmacao_automatica", "max_parcelas", "intervalo_dias", "prazo_primeira_dias"} {
		corpo[k] = f[k]
	}
	expect(t, a.do("PUT", "/v1/financeiro/formas-pagamento/"+f["id"].(string), corpo), 200)
	if onbSug(t, a).Sugestoes.FormasPadrao {
		t.Fatal("depois que a empresa mexeu, as formas não são mais o padrão: a tela não pode remarcar sozinha")
	}
}

func TestOnboardingDiaADiaPelosDados(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Onb Dia")
	s := onbLer(t, a)
	for _, id := range []string{"dados", "receber", "notas", "equipe"} {
		if p := s.passo(t, id); p.Estado != "pendente" || !p.Permitido {
			t.Fatalf("%s no começo: %+v", id, p)
		}
	}
	feito := func(id string) {
		t.Helper()
		if p := onbLer(t, a).passo(t, id); p.Estado != "feito" || p.Origem != "dados" {
			t.Fatalf("%s pelos dados: %+v", id, p)
		}
	}
	tenant := tenantDe(t, h, email)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// os dados de exemplo não contam como dados trazidos
	expect(t, a.do("POST", "/v1/dados-exemplo/carregar", nil), 200)
	if p := onbLer(t, a).passo(t, "dados"); p.Estado != "pendente" {
		t.Fatalf("só dados de exemplo: %+v", p)
	}
	exec(`INSERT INTO importacoes (id, tenant_id, entidade, arquivo, status) VALUES (gen_random_uuid(), $1, 'clientes', 'c.csv', 'mapeamento')`, tenant)
	if onbLer(t, a).passo(t, "dados").Estado != "pendente" {
		t.Fatal("importação não terminada não vale")
	}
	exec(`UPDATE importacoes SET status = 'concluida' WHERE tenant_id = $1`, tenant)
	feito("dados")

	expect(t, a.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Inter", "banco": "077 · Banco Inter", "modalidade": "pj", "integracao": "ofx",
		"saldo_inicial": "", "regra_cpf_cnpj": true, "regra_exata": true, "regra_aproximada": true, "regra_descricao": false, "ativo": true}), 201)
	feito("receber")

	exec(`UPDATE lojas SET cnpj = $2 WHERE tenant_id = $1`, tenant, cnpjLoja)
	const senha = "senha-a1-123"
	expect(t, a.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	feito("notas")

	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Colega", "colega.onbdia@nitrous.test", gid, loja), 201)
	feito("equipe")

	// outra empresa não herda nada
	b, _ := h.empresa("Onb Dia B")
	for _, id := range []string{"dados", "receber", "notas", "equipe"} {
		if p := onbLer(t, b).passo(t, id); p.Estado != "pendente" {
			t.Fatalf("empresa B, %s: %+v", id, p)
		}
	}
	// quem já cadastrou um cliente de verdade já está com os dados aqui
	expect(t, b.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente de Verdade"}), 201)
	if p := onbLer(t, b).passo(t, "dados"); p.Estado != "feito" || p.Origem != "dados" {
		t.Fatalf("com cliente de verdade: %+v", p)
	}
	// e com um produto, também
	d, _ := h.empresa("Onb Dia Produto")
	montarVendas(t, d)
	if p := onbLer(t, d).passo(t, "dados"); p.Estado != "feito" || p.Origem != "dados" {
		t.Fatalf("com produto de verdade: %+v", p)
	}
}

// Cada passo pede a permissão do próprio service: sem ela aparece sem contar no progresso.
func TestOnboardingPermissaoDoPasso(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Perm")
	c, _ := usuarioNoGrupo(t, h, a, "Admin do financeiro", []string{"config.empresa", "financeiro.auxiliares.editar"})
	s := onbLer(t, c)
	if p := s.passo(t, "receber"); !p.Permitido || !p.Contado {
		t.Fatalf("receber: %+v", p)
	}
	for _, id := range []string{"notas", "equipe"} {
		if p := s.passo(t, id); p.Permitido {
			t.Fatalf("%s sem a permissão: %+v", id, p)
		}
	}
	if total := onbLer(t, a).Total; s.Total != total-2 {
		t.Fatalf("total: %d (dona %d)", s.Total, total)
	}
}

func TestOnboardingConvitePeloWhatsApp(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Zap")
	b, _ := h.empresa("Onb Zap Sem Canal")
	convidar := func(c *client, email, numero string) resp {
		t.Helper()
		return c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Colega Zap", "email": email, "lojas": []string{meDe(t, c)["loja_atual"].(map[string]any)["id"].(string)},
			"acesso": map[string]any{"permitir": true, "grupo_id": grupoID(t, c, "Vendedor"), "convidar": true, "convidar_whatsapp": numero}})
	}
	contar := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const email = "zap.onb@nitrous.test"
	usuarios := `SELECT count(*) FROM users WHERE lower(email) = $1`

	// sem canal ligado: recusa no campo e não cria ninguém
	r := convidar(a, email, "(71) 99999-0000")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "acesso.convidar_whatsapp") || contar(usuarios, email) != 0 {
		t.Fatalf("sem canal: %s", r.Body)
	}
	expect(t, a.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}), 200)
	expect(t, convidar(a, email, "123"), 422)
	// o canal é da empresa: a outra não usa o dela
	expect(t, convidar(b, "outra.onb@nitrous.test", "(71) 99999-0000"), 422)

	h.app.MensageriaFake.Reiniciar()
	expect(t, convidar(a, email, "(71) 99999-0000"), 201)
	if _, err := h.app.Mensageria.Rodada(context.Background()); err != nil {
		t.Fatal(err)
	}
	var texto string
	for _, e := range h.app.MensageriaFake.Enviadas() {
		if e.Mensagem.Destino == "5571999990000" {
			texto = e.Mensagem.Texto
		}
	}
	m := reTokenRedefinicao.FindStringSubmatch(texto)
	if m == nil || strings.Contains(texto, email) {
		t.Fatalf("mensagem: %q", texto)
	}
	// quem é convidado pelo WhatsApp também cai no fluxo curto no primeiro acesso
	if n := contar(`SELECT count(*) FROM onboarding_passos o JOIN users u ON u.id = o.user_id WHERE lower(u.email) = $1 AND o.passo = 'convidado' AND o.estado = 'pendente'`, email); n != 1 {
		t.Fatalf("fluxo do convidado: %d marca(s)", n)
	}
	// o link não vai por e-mail, não vira conversa e não fica na auditoria
	if n := len(mensagensPara(h, email)); n != 0 {
		t.Fatalf("o convite pelo WhatsApp mandou %d e-mail(s)", n)
	}
	if n := contar(`SELECT count(*) FROM msg_conversa_msgs`); n != 0 {
		t.Fatalf("convite espelhado nas conversas: %d", n)
	}
	if n := contar(`SELECT count(*) FROM audit_log WHERE dados::text LIKE '%' || $1 || '%'`, m[1]); n != 0 {
		t.Fatal("o token foi para a auditoria")
	}
	// o relatório do titular (LGPD) do mesmo número não entrega o link
	r = a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Titular do número", "telefone": "(71) 99999-0000"})
	expect(t, r, 201)
	r = a.do("POST", "/v1/clientes/"+r.M()["id"].(string)+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "no balcão"})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "convite de acesso") || strings.Contains(string(r.Body), m[1]) {
		t.Fatalf("relatório do titular: %s", r.Body)
	}
	expect(t, redefinir(h, m[1], "senha-do-colega-123"), 204)
	login(t, h, email, "senha-do-colega-123")

	// a fila recusa: a pessoa fica cadastrada e a resposta diz que o link não saiu
	for _, q := range []string{
		`CREATE OR REPLACE FUNCTION onb_recusa_convite() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN IF NEW.destino = '5571988880000' THEN RAISE EXCEPTION 'fila indisponível no teste'; END IF; RETURN NEW; END $f$`,
		`CREATE TRIGGER onb_recusa_convite BEFORE INSERT ON msg_outbox FOR EACH ROW EXECUTE FUNCTION onb_recusa_convite()`,
	} {
		h.sysExec(t, q)
	}
	t.Cleanup(func() {
		_, _ = h.db.Sys.Exec(context.Background(), `DROP TRIGGER IF EXISTS onb_recusa_convite ON msg_outbox; DROP FUNCTION IF EXISTS onb_recusa_convite()`)
	})
	r = convidar(a, "zap.falha@nitrous.test", "(71) 98888-0000")
	expect(t, r, 201)
	if r.M()["acesso"].(map[string]any)["convite_nao_saiu"] != true || contar(usuarios, "zap.falha@nitrous.test") != 1 {
		t.Fatalf("envio recusado: %s", r.Body)
	}
}

// Qualquer uso de uma forma tira a marcação automática, mesmo que ninguém tenha editado a forma.
func TestOnboardingFormaEmUsoNaoEDesmarcada(t *testing.T) {
	h := setup(t)
	padrao := func(c *client) bool { t.Helper(); return onbSug(t, c).Sugestoes.FormasPadrao }
	empresa := func(nome string) *client {
		t.Helper()
		c, _ := h.empresa(nome)
		if !padrao(c) {
			t.Fatalf("%s: a empresa nova segue o padrão", nome)
		}
		return c
	}

	// boleto configurado: a configuração não mexe na linha da forma
	c := empresa("Onb Uso Boleto")
	b := montarFin(t, c)
	if !padrao(c) {
		t.Fatal("cadastrar conta e centro de custo não é usar forma")
	}
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+b.boleto+"/boleto", configBB(b.conta2)), 200)
	if padrao(c) {
		t.Fatal("forma com boleto configurado está em uso")
	}

	// conta fixa sem lançamento gerado
	c = empresa("Onb Uso Conta Fixa")
	b = montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": "Aluguel", "valor": "500", "plano_conta_id": b.despesa,
		"forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta, "proximo_vencimento": "2099-12-05", "gerar_agora": false}), 201)
	if padrao(c) {
		t.Fatal("forma de conta fixa está em uso")
	}

	// usada em uma venda
	c = empresa("Onb Uso Venda")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-09", "valor": "15,60", "forma_id": x.formaDinheiro}}}), 201)
	if padrao(c) {
		t.Fatal("forma usada em venda está em uso")
	}
}

// O «continue de onde parou» é a numeração de PRODUÇÃO: grava com a loja em homologação, o teste não a consome e a primeira
// nota em Produção sai com o número digitado.
func TestOnboardingNumeracaoDeProducao(t *testing.T) {
	h := setup(t)
	c := empresaHomologacao(t, h, "Onb Numeracao")
	x := montarFiscal(t, c)
	senha := "senha-teste-homologacao"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"})
	cfg := configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "crt": 1, "csc_homologacao": cscAdocao, "csc_producao": "98765432109876543210987654321098"})
	cfg["nfce"].(map[string]any)["id_token_producao"] = "000002"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)

	const rota = "/v1/fiscal/numeracao-producao"
	ler := func() (ambiente, serie, producao, homologacao float64) {
		t.Helper()
		r := c.do("GET", "/v1/fiscal/config", nil)
		expect(t, r, 200)
		n, num := r.M()["nfe"].(map[string]any), r.M()["numeracao"].(map[string]any)
		return n["ambiente"].(float64), n["serie"].(float64), num["nfe_producao"].(float64), num["nfe_homologacao"].(float64)
	}
	nfe := func(m map[string]any, confirmar bool) resp {
		t.Helper()
		return c.do("PUT", rota, map[string]any{"nfe": m, "confirmar_reducao": confirmar})
	}

	expect(t, nfe(map[string]any{"proximo": 120}, false), 200)
	if amb, serie, prod, hom := ler(); amb != 2 || serie != 1 || prod != 119 || hom != 0 {
		t.Fatalf("depois de gravar: ambiente=%v serie=%v prod=%v hom=%v", amb, serie, prod, hom)
	}
	// campo vazio é «não informado»: nada muda
	expect(t, nfe(map[string]any{}, false), 200)
	// baixar o que só foi digitado pede confirmação
	r := nfe(map[string]any{"proximo": 100}, false)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "nfe.proximo") || !strings.Contains(string(r.Body), "confirme") {
		t.Fatalf("sem confirmar: %s", r.Body)
	}
	expect(t, nfe(map[string]any{"proximo": 100}, true), 200)
	expect(t, nfe(map[string]any{"proximo": 120}, false), 200)
	// trocar só a série não mexe em contador nenhum
	expect(t, nfe(map[string]any{"serie": 3}, false), 200)
	if _, serie, prod, _ := ler(); serie != 3 || prod != 0 {
		t.Fatalf("série 3 nova: serie=%v prod=%v", serie, prod)
	}
	expect(t, nfe(map[string]any{"serie": 1}, false), 200)

	// o teste em homologação gasta só a contagem dele
	expect(t, c.do("POST", "/v1/fiscal/homologacao", nil), 200)
	if amb, _, prod, hom := ler(); amb != 2 || prod != 119 || hom == 0 {
		t.Fatalf("depois do teste: ambiente=%v prod=%v hom=%v", amb, prod, hom)
	}

	// quem não edita a configuração fiscal não grava, e outra empresa não alcança a loja
	sem, _ := usuarioNoGrupo(t, h, c, "Só vê notas", []string{"fiscal.notas.ver"})
	expect(t, sem.do("PUT", rota, map[string]any{"nfe": map[string]any{"proximo": 500}}), 403)
	outra, _ := h.empresa("Onb Numeracao Outra")
	loja := meDe(t, c)["loja_atual"].(map[string]any)["id"].(string)
	if r := outra.do("PUT", rota+"?loja_id="+loja, map[string]any{"nfe": map[string]any{"proximo": 500}}); r.Status < 400 {
		t.Fatalf("outra empresa gravou: %s", r.Body)
	}

	// passa para Produção (como a tela fiscal faz, levando o último lido): a primeira nota é a digitada
	emProducao := cfg["nfe"].(map[string]any)
	emProducao["ambiente"], emProducao["ultimo"] = 1, 119
	cfg["nfe_ultimo_original"] = 119
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	if n := novaNFe(t, c, x, nil); n["numero"].(float64) != 120 {
		t.Fatalf("primeira nota em Produção: %v", n)
	}
	// nunca abaixo do que já foi usado, nem confirmando
	r = nfe(map[string]any{"proximo": 100}, true)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "não pode ser menor que 121") {
		t.Fatalf("abaixo do usado: %s", r.Body)
	}
}
