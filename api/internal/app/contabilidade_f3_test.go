package app_test

import (
	"context"
	csv2 "encoding/csv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var todosEscopos = map[string]any{"escopos": []string{"contab.notas.ver", "contab.financeiro.ver", "contab.estoque.ver", "contab.cadastros.ver", "contab.arquivos.gerar", "contab.periodo.fechar", "contab.pendencias"}}

// CT-06: de-para do plano de contas. Preenche a exportação e o COD_CTA dos SPED; cada empresa tem o seu.
func TestContabilidadeDeParaEExportacao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab DePara A")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab DePara A")
	ym, _ := mesCT()
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador DePara", emailContador("depara"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)

	var d struct {
		Contas          []map[string]any `json:"contas"`
		Apoio           []map[string]any `json:"apoio"`
		Total, Mapeadas int
	}
	expect(t, ce.do("GET", "/v1/contador/depara", nil), 200)
	ce.do("GET", "/v1/contador/depara", nil).JSON(&d)
	if len(d.Contas) < 5 || len(d.Apoio) != 9 || d.Mapeadas != 0 {
		t.Fatalf("de-para inicial: %d contas, %d apoio, %d mapeadas", len(d.Contas), len(d.Apoio), d.Mapeadas)
	}
	var plano, banco map[string]any
	for _, l := range d.Contas {
		if l["origem"] == "plano_conta" && plano == nil {
			plano = l
		}
		if l["origem"] == "conta_bancaria" && banco == nil {
			banco = l
		}
	}
	if plano == nil || banco == nil {
		t.Fatal("o plano e a conta bancária de fábrica deviam aparecer")
	}
	// grava: conta do plano, conta bancária e contas de apoio
	corpo := map[string]any{
		"itens": []map[string]any{
			{"origem": "plano_conta", "id": plano["id"], "cod_cta": "4.1.77", "nome_cta": "Conta do contador"},
			{"origem": "conta_bancaria", "id": banco["id"], "cod_cta": "1.1.01.9"},
		},
		"apoio": []map[string]any{{"chave": "clientes", "cod_cta": "1.1.02.01"}, {"chave": "receita_vendas", "cod_cta": "3.1.01"}, {"chave": "compras_estoque", "cod_cta": "1.1.05"}, {"chave": "fornecedores", "cod_cta": "2.1.01"}},
	}
	r := ce.do("PUT", "/v1/contador/depara", corpo)
	expect(t, r, 200)
	r.JSON(&d)
	if d.Mapeadas != 2 {
		t.Fatalf("mapeadas: %d", d.Mapeadas)
	}
	// a exportação usa os códigos do contador nas notas
	e := ce.do("POST", "/v1/contador/exportacoes", map[string]any{"competencia": ym})
	expect(t, e, 200)
	csv := ce.do("GET", "/v1/contador/arquivos/"+e.M()["id"].(string)+"/arquivo", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "1.1.02.01;3.1.01;") || !strings.Contains(string(csv.Body), "1.1.05;2.1.01;") || strings.Contains(string(csv.Body), "Receita de vendas") {
		t.Fatalf("CSV sem o de-para:\n%s", csv.Body)
	}
	// o SPED ICMS/IPI cita a conta no C170 e abre o 0500
	loja := x.b.loja
	r = ce.do("POST", "/v1/contador/sped/icms-ipi", map[string]any{"competencia": ym, "loja_id": loja, "cod_receita": "0806", "vencimento": ym[:4] + "-12-09", "itens_de_saida": true})
	expect(t, r, 200)
	if r.M()["gerado"] != true {
		t.Fatalf("SPED: %s", r.Body)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil)
	if !strings.Contains(string(arq.Body), "|3.1.01|Receita de vendas|") || !strings.Contains(string(arq.Body), "|1.1.05|") {
		t.Errorf("0500 e COD_CTA no SPED:\n%s", arq.Body)
	}
	// a EFD Contribuições pega a conta de receita do de-para quando o pedido não traz
	r = ce.do("POST", "/v1/contador/sped/contribuicoes/checar", map[string]any{"competencia": ym})
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "cod_cta") {
		t.Errorf("com a conta de receita no de-para não devia avisar COD_CTA: %s", r.Body)
	}

	// CSV: exporta, ajusta e importa de volta
	exp := ce.do("GET", "/v1/contador/depara/csv", nil)
	expect(t, exp, 200)
	texto := strings.Replace(string(exp.Body), "4.1.77", "4.1.88", 1)
	r = ce.do("POST", "/v1/contador/depara/importar", map[string]any{"csv": texto, "modo": "depara", "aplicar": true})
	expect(t, r, 200)
	if r.M()["aplicadas"].(float64) < 3 {
		t.Fatalf("importação: %s", r.Body)
	}
	ce.do("GET", "/v1/contador/depara", nil).JSON(&d)
	achou := false
	for _, l := range d.Contas {
		achou = achou || l["cod_cta"] == "4.1.88"
	}
	if !achou {
		t.Fatalf("o CSV importado não trocou o código: %v", d.Contas)
	}
	// plano do escritório: sugere por nome e só grava o igual
	nome := plano["nome"].(string)
	r = ce.do("POST", "/v1/contador/depara/importar", map[string]any{"csv": "codigo;nome\n9.9.99;" + strings.ToUpper(nome) + "\n", "modo": "plano_contador"})
	expect(t, r, 200)
	var imp struct{ Sugestoes []map[string]any }
	r.JSON(&imp)
	// a conta do plano já tem de-para, então a sugestão vai para outra conta livre ou nenhuma; o que importa: sem «aplicar» nada muda
	ce.do("GET", "/v1/contador/depara", nil).JSON(&d)
	if d.Mapeadas != 2 {
		t.Errorf("sugerir não grava: %d mapeadas", d.Mapeadas)
	}
	// pré-visualização conta o que o cod_cta vazio vai remover, sem gravar
	vazio := ""
	for i, ln := range strings.Split(strings.TrimRight(texto, "\n"), "\n") {
		if i > 0 && strings.HasPrefix(ln, "plano_conta;") && strings.Contains(ln, "4.1.88") {
			p := strings.Split(ln, ";")
			vazio = "origem;codigo_erp;nome_erp;cod_cta;nome_cta\n" + p[0] + ";" + p[1] + ";" + p[2] + ";;\n"
		}
	}
	if vazio == "" {
		t.Fatal("linha do plano com 4.1.88 não achada no CSV")
	}
	r = ce.do("POST", "/v1/contador/depara/importar", map[string]any{"csv": vazio, "modo": "depara"})
	expect(t, r, 200)
	if r.M()["removidas"].(float64) != 1 {
		t.Fatalf("a pré-visualização devia contar 1 remoção: %s", r.Body)
	}
	ce.do("GET", "/v1/contador/depara", nil).JSON(&d)
	if d.Mapeadas != 2 {
		t.Errorf("pré-visualizar não grava: %d mapeadas", d.Mapeadas)
	}
	// ROB-145: o arquivo exportado traz todas as contas, a maioria vazia. Só conta como aplicado o que grava ou remove.
	semCabecalho := strings.TrimPrefix(string(ce.do("GET", "/v1/contador/depara/csv", nil).Body), "\xef\xbb\xbf")
	leitor := csv2.NewReader(strings.NewReader(semCabecalho))
	leitor.Comma = ';'
	tabela, err := leitor.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	preenchidas, limpou := 0, false
	for _, ln := range tabela[1:] {
		if ln[3] != "" {
			preenchidas++
		}
		if ln[3] == "4.1.88" {
			ln[3], ln[4], limpou = "", "", true
		}
	}
	if !limpou || preenchidas >= len(tabela)-1 {
		t.Fatalf("o CSV devia ter o 4.1.88 e contas sem código: %v", tabela)
	}
	var limpo strings.Builder
	escritor := csv2.NewWriter(&limpo)
	escritor.Comma = ';'
	if err := escritor.WriteAll(tabela); err != nil {
		t.Fatal(err)
	}
	lidas := len(tabela) - 1
	for _, caso := range []struct{ aplicadas, removidas int }{
		{preenchidas, 1},     // as outras preenchidas são regravadas e a limpa é removida
		{preenchidas - 1, 0}, // de novo: a conta limpa já não tem mapeamento
	} {
		r = ce.do("POST", "/v1/contador/depara/importar", map[string]any{"csv": limpo.String(), "modo": "depara", "aplicar": true})
		expect(t, r, 200)
		var res struct{ Lidas, Aplicadas, Removidas, Ignoradas int }
		r.JSON(&res)
		if res.Lidas != lidas || res.Aplicadas != caso.aplicadas || res.Removidas != caso.removidas || res.Ignoradas != lidas-caso.aplicadas {
			t.Fatalf("contagem do de-para (%d lidas, esperado %+v): %s", lidas, caso, r.Body)
		}
	}
	// limite de linhas
	grande := "origem;codigo_erp;nome_erp;cod_cta;nome_cta\n" + strings.Repeat("plano_conta;9.9;X;1;Y\n", 5001)
	expect(t, ce.do("POST", "/v1/contador/depara/importar", map[string]any{"csv": grande, "modo": "depara"}), 422)
	// remover: código vazio
	expect(t, ce.do("PUT", "/v1/contador/depara", map[string]any{"itens": []map[string]any{{"origem": "plano_conta", "id": plano["id"], "cod_cta": ""}}}), 200)

	// isolamento: a empresa B não enxerga nem mexe no de-para de A
	b, _ := h.empresa("Contab DePara B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador DB", emailContador("deparab"), todosEscopos), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab DePara B"))
	var db struct{ Mapeadas int }
	cb.do("GET", "/v1/contador/depara", nil).JSON(&db)
	if db.Mapeadas != 0 {
		t.Fatalf("B vê o de-para de A: %d", db.Mapeadas)
	}
	expect(t, cb.do("PUT", "/v1/contador/depara", map[string]any{"itens": []map[string]any{{"origem": "plano_conta", "id": plano["id"], "cod_cta": "X"}}}), 404)
	// o contador sem a leitura do financeiro não vê o de-para
	d2, _, _ := aceitarConvite(t, h, ctConvite(t, h, func() *client { n, _ := h.empresa("Contab DePara C"); return n }(), "Contador DC", emailContador("deparac"), map[string]any{"escopos": []string{"contab.notas.ver"}}), senhaContador, true)
	cc := abrirEmpresa(t, d2, ctTenant(t, h, "Contab DePara C"))
	expect(t, cc.do("GET", "/v1/contador/depara", nil), 403)
	expect(t, cc.do("PUT", "/v1/contador/depara", map[string]any{}), 403)

	// no banco, sem empresa o papel da aplicação não vê linha nenhuma
	for _, tb := range []string{"contab_depara", "contab_contas_apoio", "contab_pendencias", "contab_pendencia_msgs"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tb).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s sem empresa: %d %v", tb, n, err)
		}
		if _, err := h.api.Sys.Exec(ctx, `SELECT count(*) FROM `+tb); err == nil {
			t.Errorf("nitrous_sys não deveria ler %s", tb)
		}
	}

	// MCP
	s, err := mcpSession(t, h, ce.token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_ver_depara", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), "receita_vendas") {
		t.Fatalf("MCP depara: %v", res.Content)
	}
}

// CT-08: relatórios de conferência.
func TestContabilidadeConferencia(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab Conf")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab Conf")
	ym, _ := mesCT()
	semearSPED(t, h, tenant, x.b.loja, ym, "")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Conf", emailContador("conf"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	q := "?competencia=" + ym + "&loja_id=" + x.b.loja

	r := ce.do("GET", "/v1/contador/conferencia/icms"+q, nil)
	expect(t, r, 200)
	m := r.M()
	if m["debitos"] != "36.00" || m["creditos"] != "18.00" || m["icms_recolher"] != "18.00" || m["fecha"] != true {
		t.Fatalf("ICMS: %s", r.Body)
	}
	r = ce.do("GET", "/v1/contador/conferencia/cfop"+q, nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"cfop":"5102"`) || !strings.Contains(string(r.Body), `"operacao":"entrada"`) || r.M()["total_saidas"] != "200.00" {
		t.Fatalf("CFOP: %s", r.Body)
	}
	if r.M()["saidas_liquidas"] != "200.00" || r.M()["entradas_liquidas"] != "100.00" || !strings.Contains(string(r.Body), `"devolucao":false`) {
		t.Fatalf("CFOP líquido: %s", r.Body)
	}
	if m["difal"] != "0.00" {
		t.Fatalf("DIFAL: %s", r.Body)
	}
	if csv := ce.do("GET", "/v1/contador/conferencia/cfop/csv"+q, nil); csv.Status != 200 || !strings.Contains(string(csv.Body), "operacao;cfop;cst;devolucao") || !strings.Contains(string(csv.Body), "5102") {
		t.Fatalf("CSV do CFOP: %d %.200q", csv.Status, csv.Body)
	}
	// NCM vazio e nota sem natureza aparecem nas divergências, com onde corrigir
	r = ce.do("GET", "/v1/contador/conferencia/divergencias"+q, nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "item_ncm") || !strings.Contains(string(r.Body), `"onde":"itens"`) || r.M()["bloqueantes"].(float64) < 1 {
		t.Fatalf("divergências: %s", r.Body)
	}
	// a empresa vê a mesma lista (todas as lojas), com a loja em cada linha, e baixa o CSV; o contador não usa esta rota
	re := c.do("GET", "/v1/fiscal/divergencias?competencia="+ym, nil)
	expect(t, re, 200)
	if !strings.Contains(string(re.Body), "item_ncm") || !strings.Contains(string(re.Body), `"loja":`) || re.M()["bloqueantes"] != r.M()["bloqueantes"] {
		t.Fatalf("divergências da empresa: %s x %s", re.Body, r.Body)
	}
	if csv := c.do("GET", "/v1/fiscal/divergencias/csv?competencia="+ym, nil); csv.Status != 200 || !strings.Contains(string(csv.Body), "Gravidade;Loja") || !strings.Contains(csv.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("CSV das divergências: %d %.200q", csv.Status, csv.Body)
	}
	expect(t, c.do("GET", "/v1/fiscal/divergencias?competencia=abc", nil), 422)
	r = ce.do("GET", "/v1/contador/conferencia/contrib?competencia="+ym, nil)
	expect(t, r, 200)
	if r.M()["pis"].(map[string]any)["contribuicao"] != "3.30" {
		t.Fatalf("PIS: %s", r.Body)
	}
	// só lê: nada foi gravado, e outra empresa não confere uma loja que não é dela
	var lista []map[string]any
	ce.do("GET", "/v1/contador/arquivos?competencia="+ym, nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("conferir não grava: %v", lista)
	}
	b, _ := h.empresa("Contab Conf B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador CfB", emailContador("confb"), nil), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab Conf B"))
	if st := cb.do("GET", "/v1/contador/conferencia/icms"+q, nil).Status; st != 422 && st != 404 && st != 403 {
		t.Errorf("loja de outra empresa respondeu %d", st)
	}
	s, err := mcpSession(t, h, ce.token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_conferencia_icms", Arguments: map[string]any{"competencia": ym, "loja_id": x.b.loja}})
	if res.IsError || !strings.Contains(textoMCP(res), "36.00") {
		t.Fatalf("MCP: %v", res.Content)
	}
}

// CT-09: checklist do fechamento e pendências com a empresa (impedem o SPED e o fechamento).
func TestContabilidadePendenciasEChecklist(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab Pend")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab Pend")
	ym, _ := mesCT()
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	// nota de entrada lançada à mão (sem XML)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_nome, fornecedor_documento, valor_total, xml)
		VALUES (gen_random_uuid(), $1, $2, 'nfe', $3, '88', '1', $4::date, 'Sem XML', '44555666000100', 50, '')`, tenant, x.b.loja, strings.Repeat("7", 44), ym+"-06"); err != nil {
		t.Fatal(err)
	}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Pend", emailContador("pend"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)

	r := ce.do("GET", "/v1/contador/checklist?competencia="+ym, nil)
	expect(t, r, 200)
	var ck struct {
		Itens     []map[string]any `json:"itens"`
		Pendentes int
		Pronto    bool
	}
	r.JSON(&ck)
	por := map[string]map[string]any{}
	for _, i := range ck.Itens {
		por[i["codigo"].(string)] = i
	}
	if por["notas_sem_xml"]["quantidade"].(float64) != 1 || por["notas_sem_xml"]["status"] != "pendente" || por["notas_sem_xml"]["rota_empresa"] == "" {
		t.Fatalf("nota sem XML: %v", por["notas_sem_xml"])
	}
	if por["compras_sem_entrada"]["quantidade"].(float64) != 2 || por["depara_faltando"]["aba_portal"] != "plano" || por["sped_icms"]["status"] != "aviso" || ck.Pronto {
		t.Fatalf("checklist: %s", r.Body)
	}
	// a empresa lê o mesmo checklist, pela tela dela
	expect(t, c.do("GET", "/v1/contabilidade/checklist?competencia="+ym, nil), 200)

	// o contador abre uma pendência impeditiva; a empresa vê, responde e o e-mail vai para o outro lado
	r = ce.do("POST", "/v1/contador/pendencias", map[string]any{"competencia": ym, "tipo": "nota", "referencia": "NF 88", "titulo": "Enviar o XML da NF 88", "mensagem": "Falta o XML da nota 88.", "bloqueia": true})
	expect(t, r, 200)
	pid := r.M()["id"].(string)
	var cart struct{ Empresas []map[string]any }
	ct.do("GET", "/v1/contador/carteira?competencia="+ym, nil).JSON(&cart)
	if len(cart.Empresas) != 1 {
		t.Fatalf("carteira: %v", cart.Empresas)
	}
	var lista []map[string]any
	expect(t, c.do("GET", "/v1/contabilidade/pendencias?status=abertas", nil), 200)
	c.do("GET", "/v1/contabilidade/pendencias?status=abertas", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["titulo"] != "Enviar o XML da NF 88" || len(lista[0]["mensagens"].([]any)) != 1 {
		t.Fatalf("a empresa não viu a pendência: %v", lista)
	}
	// impede o SPED e o fechamento
	r = ce.do("POST", "/v1/contador/sped/checar", map[string]any{"competencia": ym, "loja_id": x.b.loja})
	if !strings.Contains(string(r.Body), "pendencia_contador") {
		t.Errorf("a pendência devia bloquear o SPED: %s", r.Body)
	}
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 409)
	// gera o SPED com a pendência aberta: o registro fica com a pendência contada; o checklist recalcula ao vivo
	expect(t, ce.do("POST", "/v1/contador/sped/icms-ipi", map[string]any{"competencia": ym, "loja_id": x.b.loja}), 200)
	qtdSPED := func() float64 {
		var k struct{ Itens []map[string]any }
		ce.do("GET", "/v1/contador/checklist?competencia="+ym, nil).JSON(&k)
		for _, i := range k.Itens {
			if i["codigo"] == "sped_icms" {
				return i["quantidade"].(float64)
			}
		}
		t.Fatal("sem item sped_icms")
		return 0
	}
	comPend := qtdSPED()
	if comPend < 1 {
		t.Fatalf("o SPED gerado com a pendência devia contar bloqueio: %v", comPend)
	}
	// a empresa responde (fica «respondida», continua impedindo) e NÃO pode dar baixa numa pendência impeditiva; o contador resolve
	r = c.do("POST", "/v1/contabilidade/pendencias/"+pid+"/mensagens", map[string]any{"texto": "Enviado por e-mail."})
	expect(t, r, 200)
	if r.M()["status"] != "respondida" {
		t.Fatalf("status: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/contabilidade/pendencias/"+pid+"/resolver", map[string]any{}), 403)
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 409)
	r = ce.do("POST", "/v1/contador/pendencias/"+pid+"/resolver", map[string]any{})
	expect(t, r, 200)
	if r.M()["status"] != "resolvida" {
		t.Fatalf("resolver: %s", r.Body)
	}
	if depois := qtdSPED(); depois >= comPend {
		t.Errorf("baixar a pendência devia reduzir o bloqueio do SPED no checklist (antes %v, depois %v)", comPend, depois)
	}
	expect(t, ce.do("POST", "/v1/contador/pendencias/"+pid+"/resolver", map[string]any{}), 409)
	expect(t, ce.do("POST", "/v1/contador/pendencias/"+pid+"/mensagens", map[string]any{"texto": "x"}), 409)
	// liberado: o fechamento passa (com aviso confirmado)
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 200)

	// escopo: sem «Pendências com a empresa» o contador não abre pendência
	d, _ := h.empresa("Contab Pend Sem")
	ctD, _, _ := aceitarConvite(t, h, ctConvite(t, h, d, "Contador PD", emailContador("pendd"), nil), senhaContador, true)
	cd := abrirEmpresa(t, ctD, ctTenant(t, h, "Contab Pend Sem"))
	expect(t, cd.do("POST", "/v1/contador/pendencias", map[string]any{"competencia": ym, "tipo": "outro", "titulo": "Teste"}), 403)
	// isolamento: a pendência de A não existe para B (nem resolver, nem responder)
	b, _ := h.empresa("Contab Pend B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador PB", emailContador("pendb"), todosEscopos), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab Pend B"))
	var lb []map[string]any
	cb.do("GET", "/v1/contador/pendencias", nil).JSON(&lb)
	if len(lb) != 0 {
		t.Fatalf("B vê pendência de A: %v", lb)
	}
	expect(t, cb.do("POST", "/v1/contador/pendencias/"+pid+"/mensagens", map[string]any{"texto": "x"}), 404)
	expect(t, b.do("POST", "/v1/contabilidade/pendencias/"+pid+"/resolver", map[string]any{}), 404)
}

// fiscal-54: o SPED Fiscal não gera o E300; com DIFAL nas saídas a checagem e a conferência avisam o valor.
func TestContabilidadeSPEDAvisaDIFAL(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab DIFAL")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab DIFAL")
	const ym = "2026-03"
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador DIFAL", emailContador("difal"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	q := "?competencia=" + ym + "&loja_id=" + x.b.loja

	r := ce.do("GET", "/v1/contador/conferencia/icms"+q, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "difal_destino") {
		t.Fatalf("sem DIFAL não avisa: %s", r.Body)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE nota_itens SET tributos = jsonb_set(tributos, '{difal}', '{"valor_destino":"12.34","valor_fcp":"0.00"}')
		WHERE tenant_id = $1 AND codigo = 'ARROZ1'`, tenant); err != nil {
		t.Fatal(err)
	}
	r = ce.do("GET", "/v1/contador/conferencia/icms"+q, nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "difal_destino") || !strings.Contains(string(r.Body), "vICMSUFDest, R$ 12,34") || strings.Contains(string(r.Body), "fcp_destino") {
		t.Fatalf("aviso do DIFAL: %s", r.Body)
	}
	r = ce.do("POST", "/v1/contador/sped/checar", map[string]any{"competencia": ym, "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": "2026-04-09"})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "difal_destino") {
		t.Fatalf("checagem do SPED: %s", r.Body)
	}
}
