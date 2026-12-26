package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// sped-58: o estoque escriturado (K200) nasce desligado e só o administrador liga; desligado, o arquivo sai igual byte a byte.
// FCP-ST da compra, frete sem CT-e e ativo imobilizado: o que o arquivo leva e o que só avisa.
func TestContabilidadeSPEDBlocoKEFrete(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab BlocoK")
	x := montarFiscal(t, c) // o produto «Arroz 5 kg» começa com 8 em estoque
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab BlocoK")
	const ym = "2026-03"
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE estoque_movimentos SET created_at = '2026-03-10 12:00-03' WHERE tenant_id = $1`, tenant)
	// compra com ST e FCP-ST, frete por conta da loja (modFrete 1)
	xml := `<nfeProc><NFe><infNFe><ide><mod>55</mod><serie>1</serie><nNF>88</nNF></ide><emit><CNPJ>44555666000100</CNPJ><xNome>Fornecedor SPED</xNome><IE>5555</IE><enderEmit><xLgr>Rua F</xLgr><nro>1</nro><xBairro>Centro</xBairro><cMun>2927408</cMun></enderEmit></emit>
<det nItem="1"><prod><cProd>FORN10</cProd><cEAN>SEM GTIN</cEAN><xProd>Bebida com ST</xProd><NCM>22021000</NCM><CFOP>5401</CFOP><uCom>UN</uCom><qCom>5.0000</qCom><vProd>100.00</vProd></prod>
<imposto><ICMS><ICMS10><orig>0</orig><CST>10</CST><vBC>100.00</vBC><pICMS>18.00</pICMS><vICMS>18.00</vICMS><vBCST>140.00</vBCST><pICMSST>18.00</pICMSST><vICMSST>7.20</vICMSST><vBCFCPST>140.00</vBCFCPST><pFCPST>2.00</pFCPST><vFCPST>2.80</vFCPST></ICMS10></ICMS></imposto></det>
<total><ICMSTot><vBC>100.00</vBC><vICMS>18.00</vICMS><vBCST>140.00</vBCST><vST>7.20</vST><vFCPST>2.80</vFCPST><vProd>100.00</vProd><vNF>110.00</vNF></ICMSTot></total><transp><modFrete>1</modFrete></transp></infNFe></NFe></nfeProc>`
	exec(`INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_nome, fornecedor_documento, valor_total, xml)
		VALUES (gen_random_uuid(), $1, $2, 'nfe', $3, '88', '1', '2026-03-06', 'Fornecedor SPED', '44555666000100', 110, $4)`, tenant, x.b.loja, chaveDe(int(seq.Add(1))*100), xml)

	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador BlocoK", emailContador("blocok"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	corpo := map[string]any{"competencia": ym, "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": "2026-04-09"}
	gerar := func() string {
		t.Helper()
		r := ce.do("POST", "/v1/contador/sped/icms-ipi", corpo)
		expect(t, r, 200)
		g := r.M()
		if g["gerado"] != true {
			t.Fatalf("geração: %s", r.Body)
		}
		arq := ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
		expect(t, arq, 200)
		return string(arq.Body)
	}
	antes := gerar()
	if !strings.Contains(antes, "|K001|1|") || strings.Contains(antes, "|K200|") {
		t.Fatalf("desligado: %s", antes)
	}
	// inventário de produto sem código de barras nem CEST (colunas nulas): a geração não pode cair
	corpo["incluir_inventario"] = true
	if inv := gerar(); !strings.Contains(inv, "|H010|") {
		t.Errorf("inventário:\n%s", inv)
	}
	delete(corpo, "incluir_inventario")

	// só administrador liga
	fiscal, _ := usuarioComPerms(t, h, c, "Fiscal", "fiscal.blocok@nitrous.test", []string{"fiscal.auxiliares.ver", "fiscal.auxiliares.editar"})
	expect(t, fiscal.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_bloco_k": true})), 403)
	rc := c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_bloco_k": true}))
	expect(t, rc, 200)
	if rc.M()["efd_bloco_k"] != true {
		t.Fatalf("chave: %s", rc.Body)
	}
	var auditado int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND dados ? 'efd_bloco_k'`, tenant).Scan(&auditado); err != nil || auditado != 1 {
		t.Errorf("auditoria da chave: %d %v", auditado, err)
	}
	// configBody volta a loja para SP; omitir a chave mantém o valor
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	com := gerar()
	for _, want := range []string{"|K001|0|", "|K010|2|", "|K100|01032026|31032026|", "|K200|31032026|", "|8,000|0||", "|K990|5|"} {
		if !strings.Contains(com, want) {
			t.Errorf("falta %q:\n%s", want, com[strings.Index(com, "|C001|"):])
		}
	}
	// o item do K200 está no 0200
	k200 := strings.Split(com[strings.Index(com, "|K200|"):], "|")
	if !strings.Contains(com, "|0200|"+k200[3]+"|Arroz 5 kg|") {
		t.Errorf("0200 do item %s do K200:\n%s", k200[3], com[:strings.Index(com, "|C001|")])
	}

	// desligado de novo, o arquivo é byte a byte o de antes
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_bloco_k": false})), 200)
	if depois := gerar(); depois != antes {
		t.Errorf("desligado mudou o arquivo:\n%s\n---\n%s", antes, depois)
	}

	// FCP-ST com a apuração da ST ligada: só no VL_OPR da compra (7,20 de ST + 2,80 de FCP-ST)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "efd_difal_st": true})), 200)
	st := gerar()
	if !strings.Contains(st, "|C190|010|1401|18,00|110,00|100,00|18,00|0,00|0,00|0,00|0,00||") {
		t.Errorf("C190 com FCP-ST:\n%s", st[strings.Index(st, "|C001|"):])
	}

	// avisos: frete por conta da loja (NF-e), compra com frete pago à parte, CT-e por e-mail e ativo imobilizado
	forn := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Transportes E2E", "documento": "45723174000110"})
	expect(t, forn, 201)
	exec(`INSERT INTO compras (id, tenant_id, loja_id, tipo, numero, fornecedor_id, data_emissao, situacao_id, frete, frete_soma)
		SELECT gen_random_uuid(), $1, $2, 'produto', 9001, $3, '2026-03-07', s.id, 35, false FROM situacoes_compra s WHERE s.tenant_id = $1 LIMIT 1`, tenant, x.b.loja, forn.M()["id"])
	var endereco string
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO entrada_xml_enderecos (id, tenant_id, loja_id, codigo) VALUES (gen_random_uuid(), $1, $2, 'abcdefghijklmnop') RETURNING id::text`, tenant, x.b.loja).Scan(&endereco); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO entrada_xml_mensagens (id, tenant_id, endereco_id, loja_id, remetente_mascarado, estado, detalhes, recebida_em)
		VALUES (gen_random_uuid(), $1, $2, $3, 'f***@nitrous.test', 'erro', '[{"arquivo":"cte.xml","status":"nao_suportado","tipo":"cte"}]', '2026-03-08 12:00-03')`, tenant, endereco, x.b.loja)
	exec(`UPDATE notas_compras SET xml = replace(xml, '<CFOP>5102</CFOP>', '<CFOP>5551</CFOP>') WHERE tenant_id = $1 AND numero = '77'`, tenant)
	r := ce.do("POST", "/v1/contador/sped/checar", corpo)
	expect(t, r, 200)
	for _, want := range []string{`"frete_sem_cte"`, `"frete_compra_sem_cte"`, `"cte_recebido"`, `"ciap"`, `"fcp_st"`} {
		if !strings.Contains(string(r.Body), want) {
			t.Errorf("falta o aviso %s: %s", want, r.Body)
		}
	}
	d := ce.do("GET", "/v1/contador/conferencia/divergencias?competencia="+ym+"&loja_id="+x.b.loja, nil)
	expect(t, d, 200)
	if !strings.Contains(string(d.Body), `"ciap"`) {
		t.Errorf("divergências: %s", d.Body)
	}

	// MCP: o mesmo service
	s, err := mcpSession(t, h, ce.token) // mcp-sessao:ok token do contador, não é chave de API
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_checar_sped", Arguments: corpo})
	if res.IsError || !strings.Contains(textoMCP(res), "frete_sem_cte") {
		t.Fatalf("MCP: %v", textoMCP(res))
	}
}
