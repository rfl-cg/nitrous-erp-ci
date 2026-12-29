package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func ligarRecursosNFe(t *testing.T, c *client, transporte, ncm bool) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/fiscal/recursos-nfe", map[string]any{"transporte_retencoes": transporte, "regras_ncm": ncm}), 200)
}

func notaComTransporte55(x cenarioFiscal, destino map[string]any) map[string]any {
	b := notaBody(x, "Venda de mercadoria", destino, "3", "20,00")
	b["transporte"] = map[string]any{"modalidade": 0, "volume": map[string]any{},
		"veiculo":       map[string]any{"placa": "abc-1d23", "uf": "sp"},
		"reboques":      []map[string]any{{"placa": "DEF4567", "uf": "SP", "rntc": "12345678"}},
		"retencao_icms": map[string]any{"servico": "200,00", "base": "200,00", "aliquota": "12", "icms": "1,00", "cfop": "5353", "codigo_municipio": "3550308"}}
	b["retencoes_federais"] = map[string]any{"pis": "0,65", "irrf": "0"}
	return b
}

// nota-55: veículo, reboques e retenções ficam desligados até o administrador ligar; o ICMS retido é calculado no servidor.
func TestNota55TransporteERetencoes(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Mercado Transporte", comFalsa(f), false)

	var recursos map[string]any
	c.do("GET", "/v1/fiscal/recursos-nfe", nil).JSON(&recursos)
	if recursos["transporte_retencoes"] != false || recursos["regras_ncm"] != false {
		t.Fatalf("as chaves nascem desligadas: %v", recursos)
	}
	r := c.do("POST", "/v1/fiscal/nfe", notaComTransporte55(x, destCompleto))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "desativados") {
		t.Fatalf("recusa sem explicar: %s", r.Body)
	}
	// Sem os campos novos, nada muda com a chave desligada.
	semNovos := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00"))
	expect(t, semNovos, 201)
	if strings.Contains(string(semNovos.Body), "veiculo") || strings.Contains(string(semNovos.Body), "retencoes_federais") {
		t.Fatalf("nota sem os campos: %s", semNovos.Body)
	}

	// Só o administrador liga, mesmo para quem edita os auxiliares do fiscal.
	gerente := usuarioCom(t, h, c, "Gerente Fiscal", "gerente.fiscal@nitrous.test",
		[]string{"fiscal.notas.ver", "fiscal.notas.criar", "fiscal.auxiliares.ver", "fiscal.auxiliares.editar"})
	expect(t, gerente.do("PUT", "/v1/fiscal/recursos-nfe", map[string]any{"transporte_retencoes": true, "regras_ncm": false}), 403)
	ligarRecursosNFe(t, c, true, false)

	r = c.do("POST", "/v1/fiscal/nfe", notaComTransporte55(x, destCompleto))
	expect(t, r, 201)
	var n struct {
		ID         string
		Transporte struct {
			Veiculo      map[string]any
			Reboques     []map[string]any
			RetencaoICMS map[string]any `json:"retencao_icms"`
		}
		Retencoes map[string]any `json:"retencoes_federais"`
	}
	r.JSON(&n)
	ret := n.Transporte.RetencaoICMS
	if n.Transporte.Veiculo["placa"] != "ABC1D23" || n.Transporte.Veiculo["uf"] != "SP" || len(n.Transporte.Reboques) != 1 ||
		ret["icms"] != "24.00" || ret["aliquota"] != "12.00" || ret["cfop"] != "5353" || n.Retencoes["pis"] != "0.65" || n.Retencoes["irrf"] != nil {
		t.Fatalf("nota gravada: %s", r.Body)
	}

	// Interestadual não leva veículo (rejeição 868); NFC-e não leva nenhum grupo.
	fora := map[string]any{}
	for k, v := range destCompleto {
		fora[k] = v
	}
	fora["uf"], fora["cidade"], fora["codigo_municipio"], fora["cep"], fora["ie"] = "MG", "Belo Horizonte", "3106200", "30140071", "0623079040081"
	r = c.do("POST", "/v1/fiscal/nfe", notaComTransporte55(x, fora))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "868") {
		t.Fatalf("interestadual: %s", r.Body)
	}
	nfce := notaComTransporte55(x, nil)
	nfce["pagamentos"] = []map[string]any{{"meio": "01", "valor": "60.00"}}
	r = c.do("POST", "/v1/fiscal/nfce", nfce)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "NFC-e") {
		t.Fatalf("NFC-e: %s", r.Body)
	}

	// Emissão: os grupos vão no XML.
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+n.ID+"/emitir", nil), 200)
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+n.ID+"/xml", nil).Body)
	// As retenções federais também aparecem escritas (IN SRF 459/2004 e IN RFB 1.234/2012).
	if !strings.Contains(xml, "Retenções na fonte: PIS R$ 0,65") {
		t.Fatalf("falta a linha das retenções no infCpl: %s", xml)
	}
	for _, trecho := range []string{"<retTrib><vRetPIS>0.65</vRetPIS></retTrib>", "<vICMSRet>24.00</vICMSRet><CFOP>5353</CFOP><cMunFG>3550308</cMunFG></retTransp>",
		"<veicTransp><placa>ABC1D23</placa><UF>SP</UF></veicTransp>", "<reboque><placa>DEF4567</placa><UF>SP</UF><RNTC>12345678</RNTC></reboque>"} {
		if !strings.Contains(xml, trecho) {
			t.Fatalf("falta %s no XML: %s", trecho, xml)
		}
	}

	// Rascunho feito com a chave ligada não é emitido depois de desligada; a cópia sai sem os grupos.
	r = c.do("POST", "/v1/fiscal/nfe", notaComTransporte55(x, destCompleto))
	expect(t, r, 201)
	rascunho := r.M()["id"].(string)
	ligarRecursosNFe(t, c, false, false)
	r = c.do("POST", "/v1/fiscal/nfe/"+rascunho+"/emitir", nil)
	if r.Status < 400 || !strings.Contains(string(r.Body), "desativados") {
		t.Fatalf("emissão com a chave desligada: %d %s", r.Status, r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+rascunho+"/duplicar", nil)
	expect(t, r, 201)
	if strings.Contains(string(r.Body), `"veiculo"`) || strings.Contains(string(r.Body), "retencoes_federais") {
		t.Fatalf("cópia com a chave desligada: %s", r.Body)
	}
}

// nota-55: a regra por NCM é o terceiro nível (produto > grupo do produto > NCM) e só vale com a chave ligada.
func TestNota55RegrasPorNCM(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NCM")
	x := montarFiscal(t, c)
	regra := func(cfop string) []map[string]any {
		return []map[string]any{{"grupo_tributacao": "Venda de mercadoria", "cfop_interno": cfop}}
	}
	expect(t, c.do("POST", "/v1/fiscal/regras-ncm", map[string]any{"ncm": "123", "regras": regra("5405")}), 422)
	expect(t, c.do("POST", "/v1/fiscal/regras-ncm", map[string]any{"ncm": "10063021", "regras": []map[string]any{}}), 422)
	r := c.do("POST", "/v1/fiscal/regras-ncm", map[string]any{"ncm": "1006.30.21", "regras": regra("5405")})
	expect(t, r, 201)
	criada := r.M()
	if criada["ncm"] != "10063021" || criada["produtos"].(float64) != 1 {
		t.Fatalf("regra criada: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/regras-ncm", map[string]any{"ncm": "10063021", "regras": regra("5102")}), 422)

	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Cesta básica", "regras_fiscais": regra("5403")})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	novo := func(nome string, extra map[string]any) string {
		p := map[string]any{"ncm": "10063021", "origem": 0, "valor_venda": "20.00"}
		for k, v := range extra {
			p[k] = v
		}
		r := c.do("POST", "/v1/produtos", produto(x.b, nome, p))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	doGrupo := novo("Arroz do grupo", map[string]any{"grupo_id": grupo})
	proprio := novo("Arroz com regra", map[string]any{"grupo_id": grupo, "regras_fiscais": regra("5401")})

	cfops := func() string {
		t.Helper()
		b := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20")
		b["itens"] = []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}, {"item_id": doGrupo, "quantidade": "1", "valor_unit": "20"}, {"item_id": proprio, "quantidade": "1", "valor_unit": "20"}}
		r := c.do("POST", "/v1/fiscal/nfe/calcular", b)
		expect(t, r, 200)
		var out struct{ Itens []struct{ CFOP string } }
		r.JSON(&out)
		var s []string
		for _, it := range out.Itens {
			s = append(s, it.CFOP)
		}
		return strings.Join(s, ",")
	}
	if got := cfops(); got != "5102,5403,5401" {
		t.Fatalf("chave desligada: %s", got)
	}
	ligarRecursosNFe(t, c, false, true)
	if got := cfops(); got != "5405,5403,5401" {
		t.Fatalf("produto > grupo > NCM: %s", got)
	}

	// Grupo de tributação usado só por uma regra por NCM não é excluído nem renomeado.
	var base map[string]any
	c.do("GET", "/v1/fiscal/tributacoes/"+x.grupo["Venda de mercadoria"], nil).JSON(&base)
	regrasGrupo, _ := json.Marshal(base["regras"])
	r = c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Só do NCM", "regras": json.RawMessage(regrasGrupo)})
	expect(t, r, 201)
	soNCM := r.M()["id"].(string)
	id := criada["id"].(string)
	var atual map[string]any
	c.do("GET", "/v1/fiscal/regras-ncm/"+id, nil).JSON(&atual)
	r = c.do("PUT", "/v1/fiscal/regras-ncm/"+id, map[string]any{"ncm": "10063021", "versao": atual["atualizado_em"],
		"regras": []map[string]any{{"grupo_tributacao": "Só do NCM", "cfop_interno": "5405"}}})
	expect(t, r, 200)
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+soNCM, nil), 409)

	var lista struct{ Total int }
	c.do("GET", "/v1/fiscal/regras-ncm?q=1006.30", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("busca pelo NCM com pontos: %d", lista.Total)
	}
	expect(t, c.do("GET", "/v1/fiscal/regras-ncm/"+uuid.NewString(), nil), 404)
	expect(t, c.do("DELETE", "/v1/fiscal/regras-ncm/"+id, nil), 204)
	if got := cfops(); got != "5102,5403,5401" {
		t.Fatalf("sem a regra: %s", got)
	}
}

func TestIsolamentoRegrasNCM(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("NCM A")
	b, _ := h.empresa("NCM B")
	montarFiscal(t, a)
	xb := montarFiscal(t, b)
	ligarRecursosNFe(t, a, false, true)
	ligarRecursosNFe(t, b, false, true)
	corpo := map[string]any{"ncm": "10063021", "regras": []map[string]any{{"grupo_tributacao": "Venda de mercadoria", "cfop_interno": "5405"}}}
	r := a.do("POST", "/v1/fiscal/regras-ncm", corpo)
	expect(t, r, 201)
	ida := r.M()["id"].(string)
	var lista struct{ Total int }
	b.do("GET", "/v1/fiscal/regras-ncm", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("B viu a regra da A")
	}
	expect(t, b.do("GET", "/v1/fiscal/regras-ncm/"+ida, nil), 404)
	expect(t, b.do("PUT", "/v1/fiscal/regras-ncm/"+ida, corpo), 404)
	expect(t, b.do("DELETE", "/v1/fiscal/regras-ncm/"+ida, nil), 404)
	// A regra da A não muda a nota da B; a B pode ter a própria para o mesmo NCM.
	r = b.do("POST", "/v1/fiscal/nfe/calcular", notaBody(xb, "Venda de mercadoria", destCompleto, "1", "20"))
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"5102"`) || strings.Contains(string(r.Body), `"5405"`) {
		t.Fatalf("nota da B: %s", r.Body)
	}
	expect(t, b.do("POST", "/v1/fiscal/regras-ncm", corpo), 201)
	var linhas, empresas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), count(DISTINCT tenant_id) FROM fiscal_regras_ncm`).Scan(&linhas, &empresas); err != nil {
		t.Fatal(err)
	}
	if linhas != 2 || empresas != 2 {
		t.Fatalf("cada empresa tem a sua regra do mesmo NCM: %d linhas, %d empresas", linhas, empresas)
	}
}

func TestNota55TabelasOficiais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Tabelas")
	var cfops []struct {
		Codigo     string
		Transporte bool
	}
	c.do("GET", "/v1/consultas/cfop?q=5353", nil).JSON(&cfops)
	if len(cfops) != 1 || !cfops[0].Transporte {
		t.Fatalf("5353: %+v", cfops)
	}
	c.do("GET", "/v1/consultas/cfop?q=devolu%C3%A7%C3%A3o&direcao=entrada", nil).JSON(&cfops)
	if len(cfops) == 0 || cfops[0].Codigo[0] > '3' {
		t.Fatalf("devolução de entrada: %+v", cfops)
	}
	expect(t, c.do("GET", "/v1/consultas/cfop?direcao=x", nil), 422)
	var cests []struct{ Codigo string }
	c.do("GET", "/v1/consultas/cest?ncm=2202.10.00", nil).JSON(&cests)
	if len(cests) == 0 || cests[0].Codigo != "0300700" {
		t.Fatalf("CEST do refrigerante: %+v", cests)
	}
	expect(t, c.do("GET", "/v1/consultas/cest?ncm=abc", nil), 422)
	expect(t, c.do("GET", "/v1/consultas/cest?ncm=220210001", nil), 422)
	expect(t, h.anon().do("GET", "/v1/consultas/cest?ncm=22021000", nil), 401)
}

// nota-55: as ferramentas MCP das tabelas, das regras por NCM e dos textos de e-mail chamam o mesmo service da API.
func TestNota55FerramentasMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP NCM")
	montarFiscal(t, c)
	// a classe fiscal vem bloqueada para agentes: a empresa libera a fila de aprovação
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente NCM")

	if itens := mapaMCP(t, ag, "consultar_cfop", map[string]any{"busca": "5353"})["itens"].([]any); len(itens) != 1 {
		t.Fatalf("consultar_cfop: %v", itens)
	}
	if itens := mapaMCP(t, ag, "consultar_cest", map[string]any{"ncm": "22021000"})["itens"].([]any); len(itens) == 0 {
		t.Fatal("consultar_cest sem resultado para o refrigerante")
	}

	regras := []map[string]any{{"grupo_tributacao": "Venda de mercadoria", "cfop_interno": "5405"}}
	if _, erro := aprovada(t, c, ag, "criar_regra_ncm", map[string]any{"ncm": "10063021", "regras": regras}); erro != "" {
		t.Fatalf("criar_regra_ncm: %s", erro)
	}
	lista := itensPagina(t, ag, "listar_regras_ncm", map[string]any{"busca": "1006"})
	if len(lista) != 1 || lista[0]["ncm"] != "10063021" {
		t.Fatalf("listar_regras_ncm: %v", lista)
	}
	id := lista[0]["id"].(string)
	if vista := mapaMCP(t, ag, "ver_regra_ncm", map[string]any{"id": id}); vista["ncm"] != "10063021" {
		t.Fatalf("ver_regra_ncm: %v", vista)
	}
	regras[0]["cfop_interno"] = "5403"
	if _, erro := aprovada(t, c, ag, "atualizar_regra_ncm", map[string]any{"id": id, "ncm": "10063021", "regras": regras}); erro != "" {
		t.Fatalf("atualizar_regra_ncm: %s", erro)
	}
	if _, erro := aprovada(t, c, ag, "excluir_regra_ncm", map[string]any{"id": id}); erro != "" {
		t.Fatalf("excluir_regra_ncm: %s", erro)
	}
	if lista := itensPagina(t, ag, "listar_regras_ncm", map[string]any{}); len(lista) != 0 {
		t.Fatalf("a regra não foi excluída: %v", lista)
	}

	if itens := mapaMCP(t, ag, "listar_modelos_email_fiscal", map[string]any{})["itens"].([]any); len(itens) != 2 {
		t.Fatalf("listar_modelos_email_fiscal: %v", itens)
	}
	if _, erro := aprovada(t, c, ag, "salvar_modelo_email_fiscal", map[string]any{"modelo": "nfse", "assunto": "NFS-e [numero]", "corpo": "Olá, [cliente]."}); erro != "" {
		t.Fatalf("salvar_modelo_email_fiscal: %s", erro)
	}
}
