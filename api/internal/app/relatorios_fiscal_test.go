package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func impostoRel(r relResp, rotulo string) string {
	for _, c := range r.Impostos {
		if c["rotulo"] == rotulo {
			return c["valor"].(string)
		}
	}
	return ""
}

type notaFixa struct {
	loja, status, emissao, natureza, dest, doc string
	modelo, numero, tipoOp, forma              int
	total, icms, st, ipi, pis, cofins          string
	pagamentos                                 string
	apagada                                    bool
}

func inserirNotaFixa(t *testing.T, h *harness, n notaFixa) string {
	t.Helper()
	if n.pagamentos == "" {
		n.pagamentos = "[]"
	}
	for _, v := range []*string{&n.icms, &n.st, &n.ipi, &n.pis, &n.cofins} {
		if *v == "" {
			*v = "0"
		}
	}
	if n.forma == 0 {
		n.forma = 1
	}
	var id string
	err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO notas_fiscais(id,tenant_id,loja_id,modelo,serie,numero,status,emissao,natureza_nome,tipo_operacao,forma_emissao,destinatario,pagamentos,total,total_icms,total_st,total_ipi,total_pis,total_cofins,token,deleted_at)
 SELECT gen_random_uuid(),tenant_id,id,$2,1,$3,$4,$5::timestamptz,$6,$7,$8,jsonb_build_object('nome',$9::text,'documento',$10::text),$11::jsonb,$12::numeric,$13::numeric,$14::numeric,$15::numeric,$16::numeric,$17::numeric,gen_random_uuid()::text,CASE WHEN $18 THEN now() END FROM lojas WHERE id=$1 RETURNING id::text`,
		n.loja, n.modelo, n.numero, n.status, n.emissao, n.natureza, n.tipoOp, n.forma, n.dest, n.doc, n.pagamentos, n.total, n.icms, n.st, n.ipi, n.pis, n.cofins, n.apagada).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRelatoriosNFeNFCe(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R11")
	ctx := context.Background()
	n101 := inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 101, status: "autorizada", emissao: "2026-11-05T15:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Um", doc: "11144477735", total: "1000.00", icms: "180.00", st: "20.00", ipi: "50.00", pis: "16.50", cofins: "76.00"})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaB, modelo: 55, numero: 102, status: "autorizada", emissao: "2026-11-06T15:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Dois", doc: "04221987000125", total: "500.00", icms: "90.00", pis: "8.25", cofins: "38.00"})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 103, status: "cancelada", emissao: "2026-11-07T15:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Um", total: "300.00", icms: "54.00"})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 104, status: "rejeitada", emissao: "2026-11-08T15:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Três", total: "100.00"})
	n105 := inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 105, status: "autorizada", emissao: "2026-11-09T15:00:00Z", natureza: "Compra para comercialização", tipoOp: 0, dest: "Fornecedor X", doc: "11222333000181", total: "200.00", icms: "36.00"})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 106, status: "autorizada", emissao: "2026-11-09T15:00:00Z", natureza: "Apagada", tipoOp: 1, dest: "Apagada", total: "9000.00", icms: "900.00", apagada: true})
	// 01:00 UTC de 1º/11 ainda é 31/10 em Brasília: fora de novembro.
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 107, status: "autorizada", emissao: "2026-11-01T01:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Um", total: "10.00", icms: "1.80"})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 65, numero: 201, status: "autorizada", emissao: "2026-11-05T15:00:00Z", dest: "", total: "80.00", icms: "14.40", pis: "1.32", cofins: "6.08", pagamentos: `[{"forma_nome":"Dinheiro","valor":"100.00","troco":"20.00"}]`})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaB, modelo: 65, numero: 202, status: "autorizada", emissao: "2026-11-06T15:00:00Z", forma: 9, dest: "Consumidor Dois", total: "120.00", icms: "21.60", pis: "1.98", cofins: "9.12", pagamentos: `[{"forma_nome":"Pix","valor":"120.00"}]`})
	inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 65, numero: 203, status: "cancelada", emissao: "2026-11-07T15:00:00Z", dest: "", total: "40.00", icms: "7.20"})
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_eventos(id,tenant_id,nota_id,tipo,sequencia,texto,status) SELECT gen_random_uuid(),tenant_id,id,'carta_correcao',1,'Correção de endereço do destinatário','registrado' FROM notas_fiscais WHERE id=$1`, n105); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_itens(tenant_id,nota_id,ordem,descricao,ncm,cfop,quantidade,valor_unit,subtotal,tributos) SELECT tenant_id,id,x.ordem,'Item',x.ncm,x.cfop,1,x.sub,x.sub,x.trib::jsonb FROM notas_fiscais, (VALUES
  (1,'22021000','5102',600::numeric,'{"icms":{"valor":"108.00","valor_fcp":"4.00"},"ipi":{"valor":"30.00"},"pis":{"valor":"9.90"},"cofins":{"valor":"45.60"},"difal":{"valor_destino":"12.00","valor_fcp":"2.00"}}'),
  (2,'22021000','6102',400::numeric,'{"icms":{"valor":"72.00"},"ipi":{"valor":"20.00"},"pis":{"valor":"6.60"},"cofins":{"valor":"30.40"}}')) x(ordem,ncm,cfop,sub,trib) WHERE id=$1`, n101); err != nil {
		t.Fatal(err)
	}
	base := "?loja_id=todas&de=2026-11-01&ate=2026-11-30"
	nfe := "/v1/relatorios/nfe" + base

	// Padrão da referência: situação «Aprovada» (a nota corrigida continua aprovada; a cancelada, a rejeitada e a apagada ficam de fora).
	r := gerarRel(t, x.admin, nfe)
	if r.Total != 3 || len(r.linhas()) != 3 || valorCartao(t, r, "Notas") != "3" || valorCartao(t, r, "Valor total") != "1700.00" {
		t.Fatalf("totais: %+v", r)
	}
	for rotulo, esperado := range map[string]string{"ICMS": "306.00", "IPI": "50.00", "PIS": "24.75", "COFINS": "114.00", "ICMS-ST": "20.00", "FCP": "6.00", "DIFAL": "12.00"} {
		if got := impostoRel(r, rotulo); got != esperado {
			t.Errorf("imposto %s = %q, esperava %s (%+v)", rotulo, got, esperado, r.Impostos)
		}
	}
	// Colunas padrão da referência: Nº, Data, Razão social/Nome, Total, Situação; ordem padrão: data decrescente.
	if strings.Join(r.coluna(0), ",") != "105,102,101" {
		t.Fatalf("ordem padrão: %v", r.linhas())
	}
	if len(r.Blocos[0].Colunas) != 5 || r.Blocos[0].Colunas[2].ID != "nome" || r.linhas()[0][4] != "Corrigida" || r.linhas()[2][1] != "2026-11-05" {
		t.Fatalf("colunas: %+v %v", r.Blocos[0].Colunas, r.linhas())
	}
	// Abas extras: situação, CFOP e NCM somam as mesmas notas.
	if len(r.Blocos) != 4 || r.Blocos[1].Linhas[0][0] != "Aprovada" || r.Blocos[1].Linhas[0][1] != "2" || r.Blocos[1].Linhas[0][2] != "1500.00" {
		t.Fatalf("por situação: %+v", r.Blocos)
	}
	cfops := map[string]string{}
	for _, l := range r.Blocos[2].Linhas {
		cfops[l[0]] = l[2]
	}
	if len(cfops) != 2 || cfops["5102"] != "600.00" || cfops["6102"] != "400.00" || r.Blocos[3].Linhas[0][0] != "22021000" || r.Blocos[3].Linhas[0][2] != "1000.00" {
		t.Fatalf("por CFOP/NCM: %+v", r.Blocos)
	}
	// Situação e demais filtros.
	casos := []struct {
		q      string
		total  int
		valor  string
		numero string
	}{
		{"&situacao=todas", 5, "2100.00", ""}, {"&situacao=cancelada", 1, "300.00", "103"}, {"&situacao=rejeitada", 1, "100.00", "104"}, {"&situacao=corrigida", 1, "200.00", "105"},
		{"&tipo=entrada", 1, "200.00", "105"}, {"&tipo=saida", 2, "1500.00", ""}, {"&natureza=compra", 1, "200.00", "105"}, {"&numero=101", 1, "1000.00", "101"}, {"&numero=106", 0, "0.00", ""},
		{"&situacao=rascunho", 0, "0.00", ""}, {"&loja_id=" + x.lojaB, 1, "500.00", "102"},
	}
	for _, c := range casos {
		path := nfe + c.q
		if strings.Contains(c.q, "loja_id=") {
			path = "/v1/relatorios/nfe?de=2026-11-01&ate=2026-11-30" + c.q
		}
		got := gerarRel(t, x.admin, path)
		if got.Total != c.total || valorCartao(t, got, "Valor total") != c.valor || (c.numero != "" && got.coluna(0)[0] != c.numero) {
			t.Errorf("%s: %+v %v", c.q, got.Cartoes, got.linhas())
		}
	}
	// A data de emissão conta em Brasília.
	if got := gerarRel(t, x.admin, "/v1/relatorios/nfe?loja_id=todas&de=2026-10-31&ate=2026-10-31"); got.Total != 1 || got.coluna(0)[0] != "107" {
		t.Fatalf("fuso: %+v", got)
	}
	todas := gerarRel(t, x.admin, nfe+"&situacao=todas&colunas=numero,situacao,tipo,documento,natureza,icms,ipi&sort=numero&order=asc")
	if strings.Join(todas.coluna(1), ",") != "Aprovada,Aprovada,Cancelada,Reprovada,Corrigida" || strings.Join(todas.coluna(2), ",") != "Saída,Saída,Saída,Saída,Entrada" || todas.coluna(3)[0] != "11144477735" || todas.coluna(5)[0] != "180.00" || todas.coluna(6)[0] != "50.00" {
		t.Fatalf("colunas opcionais: %v", todas.linhas())
	}
	for _, ruim := range []string{"&situacao=xyz", "&tipo=xyz", "&numero=abc", "&cliente_id=" + x.lojaA} {
		expect(t, x.admin.do("GET", nfe+ruim, nil), 422)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/nfe?de=2026-11-30&ate=2026-11-01", nil), 422)
	// NFC-e: sem IPI, consumidor vazio vira «------», contingência e formas de pagamento (troco descontado).
	c := gerarRel(t, x.admin, "/v1/relatorios/nfce"+base)
	if c.Total != 2 || valorCartao(t, c, "Cupons") != "2" || valorCartao(t, c, "Valor total") != "200.00" || impostoRel(c, "IPI") != "" || impostoRel(c, "ICMS") != "36.00" || impostoRel(c, "PIS") != "3.30" || impostoRel(c, "COFINS") != "15.20" {
		t.Fatalf("NFC-e: %+v %+v", c.Cartoes, c.Impostos)
	}
	if strings.Join(c.coluna(2), ",") != "Consumidor Dois,------" {
		t.Fatalf("consumidor: %v", c.linhas())
	}
	pg := c.Blocos[len(c.Blocos)-1]
	formas := map[string]string{}
	for _, l := range pg.Linhas {
		formas[l[0]] = l[2]
	}
	if len(formas) != 2 || formas["Dinheiro"] != "80.00" || formas["Pix"] != "120.00" {
		t.Fatalf("formas de pagamento: %+v", pg)
	}
	if got := gerarRel(t, x.admin, "/v1/relatorios/nfce"+base+"&situacao=contingencia"); got.Total != 1 || got.coluna(0)[0] != "202" {
		t.Fatalf("contingência: %+v", got)
	}
	// NFC-e não aceita os filtros de NF-e.
	expect(t, x.admin.do("GET", "/v1/relatorios/nfce"+base+"&tipo=entrada", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/nfe"+base+"&natureza=x&nome=y", nil), 422)

	// Exportação: mesmas colunas, sem as abas.
	csv := x.admin.do("GET", "/v1/relatorios/nfe/exportar?formato=csv&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csv, 200)
	linhas := strings.Split(strings.TrimSpace(string(csv.Body)), "\n")
	if len(linhas) != 4 || !strings.Contains(linhas[0], "Razão social/Nome") || !strings.Contains(linhas[1], "Corrigida") {
		t.Fatalf("csv: %q", csv.Body)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/nfce/exportar?formato=xlsx&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil), 200)

	// Isolamento entre empresas.
	outra, _ := h.empresa("R11 Outra")
	if got := gerarRel(t, outra, nfe+"&situacao=todas"); got.Total != 0 || len(got.linhas()) != 0 || valorCartao(t, got, "Valor total") != "0.00" {
		t.Fatalf("isolamento: %+v", got)
	}

	// Loja: quem só tem a loja A não vê a nota da B nem nos totais.
	perm := []string{"relatorios.fiscal.ver", "fiscal.notas.ver"}
	u := usuarioComLojas(t, h, x.admin, "R11 Loja A", perm, []string{x.lojaA})
	got := gerarRel(t, u, nfe)
	if got.Total != 2 || valorCartao(t, got, "Valor total") != "1200.00" || impostoRel(got, "ICMS") != "216.00" || len(got.linhas()) != 2 {
		t.Fatalf("loja restrita: %+v %+v", got.Cartoes, got.Impostos)
	}
	expect(t, u.do("GET", "/v1/relatorios/nfe?loja_id="+x.lojaB+"&de=2026-11-01&ate=2026-11-30", nil), 403)
	// Permissões: o relatório e o dado de origem.
	sem := usuarioComLojas(t, h, x.admin, "R11 Sem", []string{"relatorios.vendas.ver"}, []string{x.lojaA})
	expect(t, sem.do("GET", nfe, nil), 403)
	expect(t, sem.do("GET", "/v1/relatorios/nfce/exportar", nil), 403)
	soRel := usuarioComLojas(t, h, x.admin, "R11 So Relatorio", []string{"relatorios.fiscal.ver"}, []string{x.lojaA})
	expect(t, soRel.do("GET", nfe, nil), 403)
	soNotas := usuarioComLojas(t, h, x.admin, "R11 So Notas", []string{"fiscal.notas.ver"}, []string{x.lojaA})
	expect(t, soNotas.do("GET", nfe, nil), 403)
	ids := idsCatalogo(t, u)
	if strings.Join(ids, ",") != "nfce,nfe" && strings.Join(ids, ",") != "nfe,nfce" {
		t.Fatalf("catálogo do usuário fiscal: %v", ids)
	}

	// MCP = HTTP.
	s := h.sessaoMCP(t, x.admin)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "nfe", "filtros": map[string]string{"loja_id": "todas", "de": "2026-11-01", "ate": "2026-11-30"}}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %v", err, textoMCP(res))
	}
	var m relResp
	if err = json.Unmarshal([]byte(textoMCP(res)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Total != r.Total || valorCartao(t, m, "Valor total") != "1700.00" || impostoRel(m, "ICMS") != "306.00" {
		t.Fatalf("MCP: %+v", m)
	}
}
