package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/db/dbtest"
)

// TEST-31: as ferramentas contador_* que nenhum teste chamava. O que cada uma devolve é conferido contra o que o service e a rota
// HTTP /v1/contador fazem; nenhuma delas transmite nada (SPED e pacote só geram arquivo; o fechamento só trava o mês).

// contadorRecusa exige que a chamada seja recusada (regra do service: 403, 404, 409 ou 422) e devolve o texto do erro.
func contadorRecusa(t *testing.T, ag *agenteMCP, nome string, args map[string]any) string {
	t.Helper()
	res, err := ag.s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
	if err != nil {
		return err.Error()
	}
	if !res.IsError {
		t.Fatalf("%s devia ser recusada: %s", nome, textoMCP(res))
	}
	return textoMCP(res)
}

func sessaoContador(t *testing.T, h *harness, ce *client) *agenteMCP {
	t.Helper()
	s, err := mcpSession(t, h, ce.token) // mcp-sessao:ok o token é o da sessão do contador na empresa, não uma chave de API
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &agenteMCP{t: t, s: s}
}

func TestMCPContadorFiscalPendenciasEDePara(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("MCP Contador Fiscal")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "MCP Contador Fiscal")
	ym := mesContribCT
	semearSPED(t, h, tenant, x.b.loja, ym, "") // NCM vazio: o SPED só sai depois de corrigido
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador MCP Fiscal", emailContador("mcpfisc"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	s := sessaoContador(t, h, ce)
	b, _ := h.empresa("MCP Contador Fiscal B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador MCP B", emailContador("mcpfiscb"), todosEscopos), senhaContador, true)
	sB := sessaoContador(t, h, abrirEmpresa(t, ctB, ctTenant(t, h, "MCP Contador Fiscal B")))
	corpoHTTP := "?competencia=" + ym + "&loja_id=" + x.b.loja

	// contador_listar_divergencias: o mesmo que a rota, com o NCM vazio apontando para os itens
	r := ce.do("GET", "/v1/contador/conferencia/divergencias"+corpoHTTP, nil)
	expect(t, r, 200)
	div := mapaMCP(t, s, "contador_listar_divergencias", map[string]any{"competencia": ym, "loja_id": x.b.loja})
	itens := mapasDe(div, "itens")
	if div["bloqueantes"] != r.M()["bloqueantes"] || div["avisos"] != r.M()["avisos"] || len(itens) != len(r.M()["itens"].([]any)) {
		t.Fatalf("MCP e HTTP divergem: %v / %s", div, r.Body)
	}
	if div["bloqueantes"].(float64) < 1 {
		t.Fatalf("o NCM vazio devia bloquear: %v", div)
	}
	achou := false
	for _, i := range itens {
		achou = achou || (i["codigo"] == "item_ncm" && i["onde"] == "itens")
	}
	if !achou {
		t.Fatalf("faltou a divergência item_ncm em itens: %v", itens)
	}
	contadorRecusa(t, sB, "contador_listar_divergencias", map[string]any{"competencia": ym, "loja_id": x.b.loja}) // a loja de A não existe para o contador de B (RLS)

	// corrige o NCM; sem arquivo nenhum até aqui
	if _, err := h.db.Sys.Exec(ctx, `UPDATE nota_itens SET ncm = '10063021' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if arqs := mapasDe(mapaMCP(t, s, "contador_listar_arquivos", map[string]any{"competencia": ym}), "arquivos"); len(arqs) != 0 {
		t.Fatalf("ainda não há arquivo: %v", arqs)
	}

	// contador_checar_sped: a apuração do ICMS, sem gravar geração
	par := map[string]any{"competencia": ym, "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": ym[:4] + "-12-09"}
	chk := mapaMCP(t, s, "contador_checar_sped", par)
	res, _ := chk["resumo"].(map[string]any)
	if chk["gerado"] != false || res["icms_debitos"] != "36.00" || res["icms_creditos"] != "18.00" || res["icms_recolher"] != "18.00" {
		t.Fatalf("checar_sped: %v", chk)
	}
	if arqs := mapasDe(mapaMCP(t, s, "contador_listar_arquivos", map[string]any{"competencia": ym}), "arquivos"); len(arqs) != 0 {
		t.Fatalf("checar não grava geração: %v", arqs)
	}

	// contador_gerar_sped: gera o arquivo (o Nitrous não transmite); o download é o da rota HTTP
	g := mapaMCP(t, s, "contador_gerar_sped", par)
	idSPED, _ := g["id"].(string)
	if g["gerado"] != true || g["tipo"] != "sped_icms_ipi" || g["sha256"] == "" || idSPED == "" {
		t.Fatalf("gerar_sped: %v", g)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+idSPED+"/arquivo", nil)
	expect(t, arq, 200)
	if !strings.HasPrefix(string(arq.Body), "|0000|") || !strings.Contains(string(arq.Body), "|E116|000|18,00|") || !strings.Contains(string(arq.Body), "|0806|") {
		t.Fatalf("arquivo do SPED: %.120q", arq.Body)
	}
	arqs := mapasDe(mapaMCP(t, s, "contador_listar_arquivos", map[string]any{"competencia": ym}), "arquivos")
	if len(arqs) != 1 || arqs[0]["id"] != idSPED || arqs[0]["tipo"] != "sped_icms_ipi" || arqs[0]["gerado"] != true {
		t.Fatalf("listar_arquivos: %v", arqs)
	}
	// sem o código da receita o ICMS a recolher bloqueia: não gera arquivo e devolve a lista
	bloq := mapaMCP(t, s, "contador_gerar_sped", map[string]any{"competencia": ym, "loja_id": x.b.loja})
	if bloq["gerado"] != false || bloq["bloqueantes"].(float64) < 1 {
		t.Fatalf("E116 sem código devia bloquear: %v", bloq)
	}
	expect(t, ce.do("GET", "/v1/contador/arquivos/"+bloq["id"].(string)+"/arquivo", nil), 409)
	if outros := mapasDe(mapaMCP(t, sB, "contador_listar_arquivos", map[string]any{"competencia": ym}), "arquivos"); len(outros) != 0 {
		t.Fatalf("a empresa B não vê os arquivos de A: %v", outros)
	}

	// contador_gerar_efd_contribuicoes: o fornecedor destaca PIS/Cofins com CST 01, então a empresa credita
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_compras SET xml = replace(xml, '<CST>50</CST>', '<CST>01</CST>') WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	ef := mapaMCP(t, s, "contador_gerar_efd_contribuicoes", map[string]any{"competencia": ym, "conta_receita": "3.1.01", "conta_compras": "1.1.05", "conta_despesa": "4.1.01"})
	rs, _ := ef["resumo"].(map[string]any)
	if ef["gerado"] != true || ef["tipo"] != "sped_contribuicoes" || ef["versao_leiaute"] != "006" || rs["pis_contribuicao"] != "3.30" || rs["pis_recolher"] != "1.95" || rs["cofins_recolher"] != "8.97" {
		t.Fatalf("gerar_efd_contribuicoes: %v", ef)
	}
	arq = ce.do("GET", "/v1/contador/arquivos/"+ef["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	for _, quer := range []string{"|0000|006|0||", "|M205|08|691201|1,95|", "|M605|08|585601|8,97|"} {
		if !strings.Contains(string(arq.Body), quer) {
			t.Errorf("faltou %q na EFD Contribuições", quer)
		}
	}
	porTipo := map[string]int{}
	for _, a := range mapasDe(mapaMCP(t, s, "contador_listar_arquivos", map[string]any{"competencia": ym}), "arquivos") {
		porTipo[a["tipo"].(string)]++
	}
	if porTipo["sped_icms_ipi"] != 2 || porTipo["sped_contribuicoes"] != 1 {
		t.Fatalf("arquivos por tipo: %v", porTipo)
	}

	// contador_checklist_fechamento: nota de entrada lançada à mão (sem XML) fica pendente, como na rota HTTP
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_nome, fornecedor_documento, valor_total, xml)
		VALUES (gen_random_uuid(), $1, $2, 'nfe', $3, '88', '1', $4::date, 'Sem XML', '44555666000100', 50, '')`, tenant, x.b.loja, strings.Repeat("7", 44), ym+"-06"); err != nil {
		t.Fatal(err)
	}
	ck := mapaMCP(t, s, "contador_checklist_fechamento", map[string]any{"competencia": ym})
	var semXML map[string]any
	for _, i := range mapasDe(ck, "itens") {
		if i["codigo"] == "notas_sem_xml" {
			semXML = i
		}
	}
	if semXML == nil || semXML["quantidade"].(float64) != 1 || semXML["status"] != "pendente" || ck["pronto"] != false {
		t.Fatalf("checklist: %v", ck)
	}
	if http := ce.do("GET", "/v1/contador/checklist?competencia="+ym, nil); http.M()["pendentes"] != ck["pendentes"] {
		t.Fatalf("o checklist do MCP e o da rota divergem: %v / %s", ck["pendentes"], http.Body)
	}

	// pendências: criar → a empresa vê → responder → a empresa responde → resolver; B nunca enxerga nem mexe
	cr := mapaMCP(t, s, "contador_criar_pendencia", map[string]any{"competencia": ym, "tipo": "nota", "referencia": "NF 88", "titulo": "Enviar o XML da NF 88", "mensagem": "Falta o XML da nota 88.", "bloqueia": true})
	pid, _ := cr["id"].(string)
	if pid == "" || cr["status"] != "aberta" || cr["bloqueia"] != true || cr["criada_por"] != "contador" || len(cr["mensagens"].([]any)) != 1 {
		t.Fatalf("criar_pendencia: %v", cr)
	}
	var daEmpresa []map[string]any
	c.do("GET", "/v1/contabilidade/pendencias?status=abertas", nil).JSON(&daEmpresa)
	if len(daEmpresa) != 1 || daEmpresa[0]["id"] != pid || daEmpresa[0]["titulo"] != "Enviar o XML da NF 88" {
		t.Fatalf("a empresa não viu a pendência criada pelo MCP: %v", daEmpresa)
	}
	if l := mapasDe(mapaMCP(t, s, "contador_listar_pendencias", map[string]any{"competencia": ym, "status": "abertas"}), "pendencias"); len(l) != 1 || l[0]["id"] != pid {
		t.Fatalf("listar_pendencias abertas: %v", l)
	}
	if l := mapasDe(mapaMCP(t, s, "contador_listar_pendencias", map[string]any{"status": "resolvida"}), "pendencias"); len(l) != 0 {
		t.Fatalf("nenhuma resolvida ainda: %v", l)
	}
	if l := mapasDe(mapaMCP(t, sB, "contador_listar_pendencias", map[string]any{}), "pendencias"); len(l) != 0 {
		t.Fatalf("a empresa B vê pendência de A: %v", l)
	}
	if bl := s.chama("contador_checar_sped", par); bl.IsError || !strings.Contains(textoMCP(bl), "pendencia_contador") {
		t.Fatalf("a pendência impeditiva devia bloquear o SPED: %s", textoMCP(bl))
	}
	contadorRecusa(t, s, "contador_fechar_periodo", map[string]any{"competencia": ym, "confirmar": true}) // pendência impeditiva aberta: 409

	rp := mapaMCP(t, s, "contador_responder_pendencia", map[string]any{"id": pid, "texto": "Segue o XML da NF 88 por e-mail."})
	msgs, _ := rp["mensagens"].([]any)
	if rp["status"] != "aberta" || len(msgs) != 2 || msgs[1].(map[string]any)["autor_tipo"] != "contador" || msgs[1].(map[string]any)["texto"] != "Segue o XML da NF 88 por e-mail." {
		t.Fatalf("responder_pendencia: %v", rp)
	}
	contadorRecusa(t, sB, "contador_responder_pendencia", map[string]any{"id": pid, "texto": "intruso"})
	contadorRecusa(t, sB, "contador_resolver_pendencia", map[string]any{"id": pid})
	contadorRecusa(t, s, "contador_responder_pendencia", map[string]any{"id": "nao-e-uuid", "texto": "x"})

	// a empresa responde: «respondida» (uma impeditiva continua impedindo) e o contador lê isso pelo MCP
	expect(t, c.do("POST", "/v1/contabilidade/pendencias/"+pid+"/mensagens", map[string]any{"texto": "Enviado."}), 200)
	if l := mapasDe(mapaMCP(t, s, "contador_listar_pendencias", map[string]any{"status": "respondida"}), "pendencias"); len(l) != 1 || l[0]["id"] != pid || len(l[0]["mensagens"].([]any)) != 3 {
		t.Fatalf("listar_pendencias respondidas: %v", l)
	}
	rv := mapaMCP(t, s, "contador_resolver_pendencia", map[string]any{"id": pid})
	if rv["status"] != "resolvida" || rv["resolvida_por"] == "" || rv["resolvida_em"] == nil {
		t.Fatalf("resolver_pendencia: %v", rv)
	}
	contadorRecusa(t, s, "contador_resolver_pendencia", map[string]any{"id": pid}) // já resolvida: 409
	if l := mapasDe(mapaMCP(t, s, "contador_listar_pendencias", map[string]any{"status": "abertas"}), "pendencias"); len(l) != 0 {
		t.Fatalf("depois da baixa não há aberta: %v", l)
	}
	if l := mapasDe(mapaMCP(t, s, "contador_listar_pendencias", map[string]any{"status": "resolvida"}), "pendencias"); len(l) != 1 || l[0]["id"] != pid {
		t.Fatalf("listar_pendencias resolvidas: %v", l)
	}
	if strings.Contains(textoMCP(s.chama("contador_checar_sped", par)), "pendencia_contador") {
		t.Fatal("com a baixa, a pendência não bloqueia mais o SPED")
	}

	// contador_salvar_depara: grava, a rota HTTP e o MCP leem o mesmo, e a empresa B não enxerga nem grava na conta de A
	var d struct {
		Contas []map[string]any `json:"contas"`
	}
	ce.do("GET", "/v1/contador/depara", nil).JSON(&d)
	var plano map[string]any
	for _, l := range d.Contas {
		if l["origem"] == "plano_conta" && plano == nil {
			plano = l
		}
	}
	if plano == nil {
		t.Fatal("o plano de contas de fábrica devia aparecer no de-para")
	}
	sv := mapaMCP(t, s, "contador_salvar_depara", map[string]any{
		"itens": []map[string]any{{"origem": "plano_conta", "id": plano["id"], "cod_cta": "4.1.77", "nome_cta": "Conta do contador"}},
		"apoio": []map[string]any{{"chave": "clientes", "cod_cta": "1.1.02.01"}},
	})
	codDe := func(m map[string]any, id any) string {
		for _, l := range mapasDe(m, "contas") {
			if l["id"] == id {
				return l["cod_cta"].(string)
			}
		}
		return "<sem linha>"
	}
	apoioClientes := func(m map[string]any) string {
		for _, l := range mapasDe(m, "apoio") {
			if l["chave"] == "clientes" {
				return l["cod_cta"].(string)
			}
		}
		return "<sem linha>"
	}
	if sv["mapeadas"].(float64) != 1 || codDe(sv, plano["id"]) != "4.1.77" || apoioClientes(sv) != "1.1.02.01" {
		t.Fatalf("salvar_depara: mapeadas=%v cod=%s apoio=%s", sv["mapeadas"], codDe(sv, plano["id"]), apoioClientes(sv))
	}
	var viaHTTP map[string]any
	ce.do("GET", "/v1/contador/depara", nil).JSON(&viaHTTP)
	if codDe(viaHTTP, plano["id"]) != "4.1.77" || apoioClientes(viaHTTP) != "1.1.02.01" {
		t.Fatalf("a rota HTTP não vê o de-para salvo pelo MCP: %v", viaHTTP["mapeadas"])
	}
	if deB := mapaMCP(t, sB, "contador_ver_depara", map[string]any{}); deB["mapeadas"].(float64) != 0 || apoioClientes(deB) != "" {
		t.Fatalf("o de-para de A vazou para B: %v", deB["mapeadas"])
	}
	contadorRecusa(t, sB, "contador_salvar_depara", map[string]any{"itens": []map[string]any{{"origem": "plano_conta", "id": plano["id"], "cod_cta": "X"}}})
	// código vazio remove
	rm := mapaMCP(t, s, "contador_salvar_depara", map[string]any{"itens": []map[string]any{{"origem": "plano_conta", "id": plano["id"], "cod_cta": ""}}})
	if rm["mapeadas"].(float64) != 0 || codDe(rm, plano["id"]) != "" {
		t.Fatalf("código vazio devia remover o de-para: %v", rm["mapeadas"])
	}
}

func TestMCPContadorFecharPeriodo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Contador Periodo")
	x := montarVendas(t, c)
	ym, dia := mesCT()
	todos := []string{"contab.notas.ver", "contab.financeiro.ver", "contab.estoque.ver", "contab.cadastros.ver", "contab.arquivos.gerar", "contab.periodo.fechar"}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador MCP Periodo", emailContador("mcpper"), map[string]any{"escopos": todos}), senhaContador, true)
	s := sessaoContador(t, h, abrirEmpresa(t, ct, ctTenant(t, h, "MCP Contador Periodo")))
	venda := map[string]any{"cliente_id": x.cliente, "data": dia, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	expect(t, c.do("POST", "/v1/vendas", venda), 201) // antes de fechar, tudo livre

	contadorRecusa(t, s, "contador_fechar_periodo", map[string]any{"competencia": relogioFixo(t).Format("2006-01")}) // o mês corrente não fecha
	contadorRecusa(t, s, "contador_fechar_periodo", map[string]any{"competencia": "2026-13"})
	// sem «confirmar», com avisos, só avisa: nada fecha
	av := mapaMCP(t, s, "contador_fechar_periodo", map[string]any{"competencia": ym})
	if av["fechado"] != false || len(av["avisos"].([]any)) == 0 {
		t.Fatalf("sem confirmar devia só avisar: %v", av)
	}
	expect(t, c.do("POST", "/v1/vendas", venda), 201)
	// confirmado: fecha, e a empresa passa a recusar lançamento no mês
	fe := mapaMCP(t, s, "contador_fechar_periodo", map[string]any{"competencia": ym, "confirmar": true})
	if fe["fechado"] != true {
		t.Fatalf("fechar_periodo: %v", fe)
	}
	r := c.do("POST", "/v1/vendas", venda)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	var est struct{ Bloqueios []map[string]any }
	c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	for _, b := range est.Bloqueios {
		if b["area"] == "vendas" && (b["bloqueado_ate"] == nil || !strings.HasPrefix(b["bloqueado_ate"].(string), ym)) {
			t.Errorf("vendas não ficou fechada no mês: %v", b)
		}
	}
}

func TestMCPContadorPacotes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	cen := semearPacote(t, h, "MCP Contador Pacote")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, cen.x.admin, "Contador MCP Pacote", emailContador("mcppac"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, cen.tenant)
	s := sessaoContador(t, h, ce)
	b, _ := h.empresa("MCP Contador Pacote B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador MCP PB", emailContador("mcppacb"), nil), senhaContador, true)
	sB := sessaoContador(t, h, abrirEmpresa(t, ctB, ctTenant(t, h, "MCP Contador Pacote B")))

	if l := mapasDe(mapaMCP(t, s, "contador_listar_pacotes", map[string]any{}), "pacotes"); len(l) != 0 {
		t.Fatalf("ainda não há pacote: %v", l)
	}
	g := mapaMCP(t, s, "contador_gerar_pacote", map[string]any{"mes": mesPacote})
	id, _ := g["id"].(string)
	if id == "" || g["mes"] != mesPacote {
		t.Fatalf("gerar_pacote: %v", g)
	}
	// o ZIP sai em segundo plano: contador_listar_pacotes acompanha
	var pronto map[string]any
	dbtest.Esperar(t, func() bool {
		for _, p := range mapasDe(mapaMCP(t, s, "contador_listar_pacotes", map[string]any{}), "pacotes") {
			if p["id"] == id && p["status"] == "pronto" {
				pronto = p
			}
		}
		return pronto != nil
	}, 20*time.Second, func() string { return "o pacote não ficou pronto" }, 200*time.Millisecond)
	if pronto["qtd_xml"].(float64) < 1 || pronto["mes"] != mesPacote {
		t.Fatalf("pacote pronto: %v", pronto)
	}
	zip := ce.do("GET", "/v1/contador/pacotes/"+id+"/arquivo", nil)
	expect(t, zip, 200)
	achou := false
	for _, conteudo := range abrirZIP(t, zip.Body) {
		achou = achou || strings.Contains(conteudo, cen.chaveNFeA)
	}
	if !achou {
		t.Fatalf("o ZIP devia levar o XML da nota %s", cen.chaveNFeA)
	}
	// nada foi transmitido: só o ZIP e o histórico
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pacotes_contador WHERE tenant_id = $1`, cen.tenant).Scan(&n)
	if n != 1 {
		t.Errorf("pacotes gravados: %d", n)
	}
	if l := mapasDe(mapaMCP(t, sB, "contador_listar_pacotes", map[string]any{}), "pacotes"); len(l) != 0 {
		t.Fatalf("a empresa B vê pacote de A: %v", l)
	}
}
