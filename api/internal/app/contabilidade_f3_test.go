package app_test

import (
	"context"
	csv2 "encoding/csv"
	"fmt"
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
	ym := mesContribCT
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
	ym := mesContribCT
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

// SPED-55: com «Apurar DIFAL e ST» ligada na loja (só um administrador liga), o SPED leva o C101, o E200 e o E300; desligada,
// o arquivo é o de sempre e recusa os dados por UF.
// cenarioDifalST: a loja da BA de «Contab Apura» (março de 2026) com uma venda para SP que tem DIFAL, FCP do destino e ST retida,
// a chave ainda desligada, o contador no portal e as guias de SP.
type cenarioDifalST struct {
	h      *harness
	c, ce  *client
	x      cenarioFiscal
	tenant string
	ufs    []map[string]any
}

const ymDifalST = "2026-03"

func montarDifalST(t *testing.T) cenarioDifalST {
	t.Helper()
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab Apura")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab Apura")
	semearSPED(t, h, tenant, x.b.loja, ymDifalST, "10063021")
	// loja da BA; a venda (cliente de SP) passa a ter DIFAL, FCP do destino e ST retida
	for _, sql := range []string{
		`UPDATE fiscal_lojas SET uf = 'BA', codigo_municipio = '2927408' WHERE tenant_id = $1`,
		`UPDATE nota_itens SET cfop = '6403', tributos = jsonb_set(jsonb_set(tributos, '{difal}', '{"valor_destino":"10.00","valor_fcp":"4.00"}'),
			'{icms}', (tributos->'icms') || '{"situacao":"10","base_st":"280.00","aliquota_st":"18.0000","valor_st":"14.40"}') WHERE tenant_id = $1 AND codigo = 'ARROZ1'`,
	} {
		if _, err := h.db.Sys.Exec(ctx, sql, tenant); err != nil {
			t.Fatal(err)
		}
	}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Apura", emailContador("apura"), nil), senhaContador, true)
	ufs := []map[string]any{{"uf": "SP", "st_cod_receita": "100099", "st_vencimento": "2026-04-09", "difal_cod_receita": "100102", "difal_vencimento": "2026-04-15",
		"fcp_cod_receita": "100129", "fcp_vencimento": "2026-04-15"}}
	return cenarioDifalST{h: h, c: c, ce: abrirEmpresa(t, ct, tenant), x: x, tenant: tenant, ufs: ufs}
}

// ligar liga a chave pelo administrador (a configuração recoloca a loja em SP; o cenário é da BA).
func (k cenarioDifalST) ligar(t *testing.T) {
	t.Helper()
	rc := k.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_difal_st": true}))
	expect(t, rc, 200)
	if rc.M()["efd_difal_st"] != true {
		t.Fatalf("chave: %s", rc.Body)
	}
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET uf = 'BA', codigo_municipio = '2927408' WHERE tenant_id = $1`, k.tenant); err != nil {
		t.Fatal(err)
	}
}

func TestContabilidadeSPEDDifalST(t *testing.T) {
	k := montarDifalST(t)
	h, c, ce, x, ufs := k.h, k.c, k.ce, k.x, k.ufs
	ctx := context.Background()
	const ym = ymDifalST
	base := map[string]any{"competencia": ym, "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": "2026-04-09"}
	com := func(extra map[string]any) map[string]any {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// desligada: o de sempre (ST bloqueia, DIFAL avisa) e os dados por UF são recusados
	r := ce.do("POST", "/v1/contador/sped/checar", base)
	expect(t, r, 200)
	for _, want := range []string{`"doc_st"`, `"difal_destino"`, `"fcp_destino"`} {
		if !strings.Contains(string(r.Body), want) {
			t.Fatalf("desligada falta %s: %s", want, r.Body)
		}
	}
	expect(t, ce.do("POST", "/v1/contador/sped/checar", com(map[string]any{"ufs": ufs})), 422)

	// só administrador liga
	fiscal, _ := usuarioComPerms(t, h, c, "Fiscal", "fiscal.apura@nitrous.test", []string{"fiscal.auxiliares.ver", "fiscal.auxiliares.editar"})
	expect(t, fiscal.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_difal_st": false})), 200)
	expect(t, fiscal.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_difal_st": true})), 403)
	k.ligar(t)

	// ligada sem as guias: bloqueia pedindo cada uma e não bloqueia mais a ST
	r = ce.do("POST", "/v1/contador/sped/checar", base)
	expect(t, r, 200)
	body := string(r.Body)
	for _, want := range []string{`"e250"`, `"e316_difal"`, `"e316_fcp"`, `"difal_st"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("sem guias falta %s: %s", want, body)
		}
	}
	for _, nao := range []string{`"doc_st"`, `"difal_destino"`, `"fcp_destino"`} {
		if strings.Contains(body, nao) {
			t.Fatalf("ligada ainda traz %s: %s", nao, body)
		}
	}

	r = ce.do("POST", "/v1/contador/sped/icms-ipi", com(map[string]any{"ufs": ufs}))
	expect(t, r, 200)
	g := r.M()
	if g["gerado"] != true {
		t.Fatalf("geração: %s", r.Body)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	txt := string(arq.Body)
	for _, want := range []string{
		"|C101|4,00|10,00|0,00|", "|E200|SP|01032026|31032026|", "|E210|1|0,00|0,00|0,00|0,00|0,00|14,40|0,00|0,00|14,40|0,00|14,40|0,00|0,00|",
		"|E250|999|14,40|09042026|100099|", "|E300|SP|01032026|31032026|", "|E316|000|10,00|15042026|100102|", "|E316|006|4,00|15042026|100129|",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("falta %q:\n%s", want, txt[strings.Index(txt, "|C001|"):])
		}
	}
	linhas := strings.Split(strings.TrimSuffix(txt, "\r\n"), "\r\n")
	if ult := strings.Split(linhas[len(linhas)-1], "|"); ult[2] != fmt.Sprint(len(linhas)) {
		t.Errorf("9999: %v para %d linhas", ult, len(linhas))
	}

	// ajuste com nota do mês; nota de fora e código errado são recusados
	chave := strings.Split(txt[strings.Index(txt, "|C100|1|0|99999999000191|55|00|"):], "|")[9]
	ajuste := func(cod, chave string) map[string]any {
		return com(map[string]any{"ufs": ufs, "ajustes": []map[string]any{{"codigo": cod, "descricao": "Ajuste de teste", "valor": "1.00", "documentos": []map[string]any{{"chave": chave, "valor": "1.00"}}}}})
	}
	r = ce.do("POST", "/v1/contador/sped/checar", ajuste("SP249999", chave))
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"difal_recolher":"9.00"`) {
		t.Errorf("dedução do DIFAL: %s", r.Body)
	}
	expect(t, ce.do("POST", "/v1/contador/sped/checar", ajuste("SP249999", strings.Repeat("9", 44))), 422)
	expect(t, ce.do("POST", "/v1/contador/sped/checar", ajuste("SP999999", chave)), 422)
	expect(t, ce.do("POST", "/v1/contador/sped/checar", ajuste("BA249999", chave)), 422) // E300 não se apresenta para a própria UF

	// o saldo credor do DIFAL passa sozinho para o mês seguinte
	saldo := []map[string]any{{"uf": "SP", "saldo_credor_difal": "30.00", "st_cod_receita": "100099", "st_vencimento": "2026-04-09", "fcp_cod_receita": "100129", "fcp_vencimento": "2026-04-15"}}
	r = ce.do("POST", "/v1/contador/sped/icms-ipi", com(map[string]any{"ufs": saldo}))
	expect(t, r, 200)
	if r.M()["gerado"] != true || !strings.Contains(string(r.Body), `"difal_saldo":"20.00"`) {
		t.Fatalf("saldo do DIFAL: %s", r.Body)
	}
	r = ce.do("POST", "/v1/contador/sped/icms-ipi", map[string]any{"competencia": "2026-04", "loja_id": x.b.loja})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"difal_saldo":"20.00"`) {
		t.Fatalf("saldo não passou: %s", r.Body)
	}

	// MCP: o mesmo service
	s, err := mcpSession(t, h, ce.token) // mcp-sessao:ok token do contador, não é chave de API
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_checar_sped", Arguments: com(map[string]any{"ufs": ufs})})
	if res.IsError || !strings.Contains(textoMCP(res), `difal_recolher`) {
		t.Fatalf("MCP: %v", textoMCP(res))
	}
}

// SPED-55: sem o SPED do mês anterior com a apuração, o saldo nunca vira zero calado. Primeira vez avisa; mês pulado ou só com
// pendências bloqueia até o contador informar o saldo; a retificação do mês anterior é a que vale; a inscrição de substituto segue
// sozinha até ser removida.
func TestContabilidadeSPEDDifalSTSaldoAnterior(t *testing.T) {
	k := montarDifalST(t)
	k.ligar(t)
	sp := func(extra map[string]any) []map[string]any {
		m := map[string]any{}
		for c, v := range k.ufs[0] {
			m[c] = v
		}
		for c, v := range extra {
			m[c] = v
		}
		return []map[string]any{m}
	}
	pedir := func(rota, ym string, extra map[string]any) string {
		t.Helper()
		corpo := map[string]any{"competencia": ym, "loja_id": k.x.b.loja, "cod_receita": "0806", "vencimento": "2026-04-09"}
		for c, v := range extra {
			corpo[c] = v
		}
		r := k.ce.do("POST", "/v1/contador/sped/"+rota, corpo)
		expect(t, r, 200)
		return string(r.Body)
	}
	tem := func(body string, quer ...string) {
		t.Helper()
		for _, q := range quer {
			if !strings.Contains(body, q) {
				t.Fatalf("falta %s: %s", q, body)
			}
		}
	}
	semTer := func(body string, nao ...string) {
		t.Helper()
		for _, q := range nao {
			if strings.Contains(body, q) {
				t.Fatalf("não podia ter %s: %s", q, body)
			}
		}
	}

	// primeira apuração: avisa e não bloqueia
	b := pedir("checar", "2026-03", map[string]any{"ufs": k.ufs})
	tem(b, `"saldo_uf_anterior"`, "Primeira apuração")
	semTer(b, `"saldo_uf_desconhecido"`)
	// março com saldo de DIFAL informado e inscrição de substituto: sobram 20,00
	b = pedir("icms-ipi", "2026-03", map[string]any{"ufs": sp(map[string]any{"saldo_credor_difal": "30.00", "ie_st": "123.456.789"})})
	tem(b, `"gerado":true`, `"difal_saldo":"20.00"`, `"iest":"123456789"`)
	if n := contar(t, k.h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'sped_gerado' AND dados->'informado_por_uf'->0->>'saldo_credor_difal' = '30.00'`, k.tenant); n != 1 {
		t.Fatalf("auditoria do saldo informado: %d", n)
	}

	// maio sem abril: o saldo é desconhecido, a inscrição continua e o arquivo não sai
	b = pedir("icms-ipi", "2026-05", nil)
	tem(b, `"gerado":false`, `"saldo_uf_desconhecido"`, "SPED de 04/2026", "DIFAL R$ 20,00", `"iest":"123456789"`)
	// informado (zero vale), libera
	informado := map[string]any{"ufs": []map[string]any{{"uf": "SP", "saldo_credor_st": "0", "saldo_credor_difal": "20.00", "saldo_credor_fcp": "0"}}}
	b = pedir("checar", "2026-05", informado)
	semTer(b, `"saldo_uf_desconhecido"`)
	tem(b, `"difal_saldo":"20.00"`, `"saldo_uf_anterior"`)

	// a conferência e as divergências não recebem saldos: valem os do SPED sem pendências do próprio mês
	telas := func() []string {
		t.Helper()
		var out []string
		for _, r := range []resp{
			k.ce.do("GET", "/v1/contador/conferencia/icms?competencia=2026-05&loja_id="+k.x.b.loja, nil),
			k.ce.do("GET", "/v1/contador/conferencia/divergencias?competencia=2026-05&loja_id="+k.x.b.loja, nil),
			k.c.do("GET", "/v1/fiscal/divergencias?competencia=2026-05", nil),
		} {
			expect(t, r, 200)
			out = append(out, string(r.Body))
		}
		return out
	}
	for _, tela := range telas() {
		tem(tela, `"saldo_uf_desconhecido"`)
	}
	tem(pedir("icms-ipi", "2026-05", informado), `"gerado":true`)
	for _, tela := range telas() {
		semTer(tela, `"saldo_uf_desconhecido"`, `"saldo_uf_anterior"`)
	}

	// abril só com pendências (débito sem guia): para maio, continua desconhecido
	b = pedir("icms-ipi", "2026-04", map[string]any{"ajustes": []map[string]any{{"codigo": "SP209999", "descricao": "Débito de teste", "valor": "100.00"}}})
	tem(b, `"gerado":false`, `"e316_difal"`)
	tem(pedir("checar", "2026-05", nil), `"saldo_uf_desconhecido"`)
	// abril sem pendências: o saldo passa sozinho
	b = pedir("icms-ipi", "2026-04", nil)
	tem(b, `"gerado":true`, `"difal_saldo":"20.00"`)
	b = pedir("checar", "2026-05", nil)
	tem(b, `"difal_saldo":"20.00"`)
	semTer(b, `"saldo_uf_desconhecido"`, `"saldo_uf_anterior"`)
	// abril retificado: vale a geração mais nova
	abril := map[string]any{"ufs": []map[string]any{{"uf": "SP", "saldo_credor_difal": "50.00"}}}
	pedir("icms-ipi", "2026-04", abril)
	tem(pedir("checar", "2026-05", nil), `"difal_saldo":"50.00"`)

	// retificação de abril só com pendências: segue o saldo antigo, com aviso; o mesmo com março retificado depois de abril
	pedir("icms-ipi", "2026-04", map[string]any{"ajustes": []map[string]any{{"codigo": "SP209999", "descricao": "Débito de teste", "valor": "100.00"}}})
	b = pedir("checar", "2026-05", nil)
	tem(b, `"difal_saldo":"50.00"`, `"saldo_uf_anterior"`, "geração mais nova de 04/2026")
	pedir("icms-ipi", "2026-04", abril)
	semTer(pedir("checar", "2026-05", nil), `"saldo_uf_anterior"`)
	tem(pedir("icms-ipi", "2026-03", map[string]any{"ufs": sp(map[string]any{"saldo_credor_difal": "40.00", "ie_st": "123456789"})}), `"gerado":true`)
	tem(pedir("checar", "2026-05", nil), `"saldo_uf_anterior"`, "geração mais nova de 03/2026")
	pedir("icms-ipi", "2026-04", abril)
	semTer(pedir("checar", "2026-05", nil), `"saldo_uf_anterior"`)

	// a inscrição acabou: sai do 0015 em maio e não volta em junho
	tem(pedir("checar", "2026-05", nil), `"iest":"123456789"`)
	for _, ruim := range []map[string]any{{"uf": "SP", "remover_ie_st": true, "ie_st": "123456789"}, {"uf": "SP", "ie_st": "ISENTO"}} {
		expect(t, k.ce.do("POST", "/v1/contador/sped/checar", map[string]any{"competencia": "2026-05", "loja_id": k.x.b.loja, "ufs": []map[string]any{ruim}}), 422)
	}
	r := k.ce.do("POST", "/v1/contador/sped/icms-ipi", map[string]any{"competencia": "2026-05", "loja_id": k.x.b.loja, "ufs": []map[string]any{{"uf": "SP", "remover_ie_st": true}}})
	expect(t, r, 200)
	if r.M()["gerado"] != true {
		t.Fatalf("maio: %s", r.Body)
	}
	arq := k.ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	semTer(string(arq.Body), "|0015|")
	semTer(pedir("checar", "2026-06", nil), `"iest"`, `"saldo_uf_desconhecido"`)
}
