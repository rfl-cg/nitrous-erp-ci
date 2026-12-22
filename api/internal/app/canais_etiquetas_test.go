package app_test

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CV-10: etiquetas de envio em lote e lista de separação dos pedidos dos canais, contra o Mercado Livre falso.

func (x *cenarioPedidos) etiquetas(t *testing.T, query string) (int, []map[string]any) {
	t.Helper()
	r := x.c.do("GET", "/v1/canais/pedidos/etiquetas?"+query, nil)
	expect(t, r, 200)
	var pag struct {
		Total int
		Items []map[string]any
	}
	r.JSON(&pag)
	return pag.Total, pag.Items
}

func (x *cenarioPedidos) idDe(t *testing.T, ext string) string {
	t.Helper()
	_, itens := x.etiquetas(t, "busca="+ext)
	for _, p := range itens {
		if p["ext_pedido_id"] == ext {
			return p["id"].(string)
		}
	}
	t.Fatalf("pedido %s não está na lista de etiquetas: %v", ext, itens)
	return ""
}

func falhasPor(t *testing.T, out map[string]any) map[string]map[string]any {
	t.Helper()
	m := map[string]map[string]any{}
	for _, f := range out["falhas"].([]any) {
		fm := f.(map[string]any)
		m[fm["ext_pedido_id"].(string)] = fm
	}
	return m
}

func TestCanaisEtiquetasLoteFalhasEIdempotencia(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Etiquetas Lote", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "50", "60", "MLB1")
	for _, ext := range []string{"3000001", "3000002", "3000003", "3000004", "3000005"} {
		x.mundo.AdicionarPedido(pedidoML(ext, "pago", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	}
	x.mundo.SemEnvio("3000005")                                          // sem Mercado Envios: nem aparece na lista
	x.mundo.DefinirEnvio("S3000003", "ready_to_ship", "invoice_pending") // espera a NF-e
	x.mundo.RecusarEtiquetaDoEnvio("S3000004", "Shipment is blocked")    // liberado na consulta, mas a etiqueta é recusada
	x.importarPedidos(t, conta)

	total, itens := x.etiquetas(t, "situacao=a_imprimir")
	if total != 4 || len(itens) != 4 || itens[0]["etiqueta"] != "a_imprimir" || itens[0]["ext_envio_id"] == "" {
		t.Fatalf("a lista traz os 4 pedidos com envio: %d %v", total, itens)
	}
	if n, _ := x.etiquetas(t, "busca=3000005"); n != 0 {
		t.Fatal("pedido sem envio não entra")
	}
	ids := []string{x.idDe(t, "3000001"), x.idDe(t, "3000002"), x.idDe(t, "3000003"), x.idDe(t, "3000004")}

	r := x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": ids})
	expect(t, r, 200)
	out := r.M()
	lotes := out["lotes"].([]any)
	if len(lotes) != 1 || lotes[0].(map[string]any)["qtd"] != float64(2) || lotes[0].(map[string]any)["formato"] != "pdf" {
		t.Fatalf("um arquivo com as 2 etiquetas boas: %v", out)
	}
	falhas := falhasPor(t, out)
	if f := falhas["3000003"]; f == nil || f["codigo"] != "nao_liberada" || !strings.Contains(f["motivo"].(string), "NF-e") || f["repetir"] != false {
		t.Fatalf("o pedido sem NF-e fica de fora com o motivo: %v", falhas)
	}
	if f := falhas["3000004"]; f == nil || f["codigo"] != "canal" || !strings.Contains(f["motivo"].(string), "blocked") {
		t.Fatalf("a recusa do canal vira falha do pedido: %v", falhas)
	}
	lote := lotes[0].(map[string]any)["id"].(string)
	arq := x.c.do("GET", "/v1/canais/pedidos/etiquetas/"+lote+"/arquivo", nil)
	expect(t, arq, 200)
	if !bytes.HasPrefix(arq.Body, []byte("%PDF")) || !bytes.Contains(arq.Body, []byte("S3000001")) || !bytes.Contains(arq.Body, []byte("S3000002")) || bytes.Contains(arq.Body, []byte("S3000004")) {
		t.Fatalf("o PDF junta só as etiquetas boas: %q", arq.Body)
	}
	if !strings.Contains(arq.Header.Get("Content-Disposition"), ".pdf") {
		t.Fatalf("nome do arquivo: %v", arq.Header)
	}
	envios := x.mundo.EnviosEtiquetados()
	// uma chamada para o grupo (recusada pelo 3000004), uma por envio para achar o culpado e uma final só com os bons
	if len(envios) == 0 || len(envios[len(envios)-1]) != 2 {
		t.Fatalf("a chamada final leva só os 2 envios bons: %v", envios)
	}
	chamadas := len(envios)

	// o mesmo pedido de novo: o mesmo arquivo, sem nova chamada de etiquetas ao canal
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": ids})
	expect(t, r, 200)
	l2 := r.M()["lotes"].([]any)[0].(map[string]any)
	if l2["id"] != lote || l2["repetido"] != true || len(x.mundo.EnviosEtiquetados()) != chamadas {
		t.Fatalf("repetir devolve o mesmo arquivo sem chamar o canal: %v", l2)
	}
	if f := falhasPor(t, r.M())["3000003"]; f == nil {
		t.Fatal("a repetição também lista as falhas")
	}

	// a lista mostra gerada / erro, e o motivo da falha
	_, itens = x.etiquetas(t, "")
	est := map[string]string{}
	for _, p := range itens {
		est[p["ext_pedido_id"].(string)] = p["etiqueta"].(string)
	}
	if est["3000001"] != "gerada" || est["3000002"] != "gerada" || est["3000003"] != "erro" || est["3000004"] != "erro" {
		t.Fatalf("situação das etiquetas: %v", est)
	}
	if n, _ := x.etiquetas(t, "situacao=com_erro"); n != 2 {
		t.Fatalf("com erro: %d", n)
	}

	// marcar como impressas: idempotente, só os pedidos do arquivo
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas/"+lote+"/impressas", nil)
	expect(t, r, 200)
	if r.M()["marcados"] != float64(2) {
		t.Fatalf("marcou 2: %v", r.M())
	}
	primeira := textoSQL(t, x.h, `SELECT etiqueta_impressa_em::text FROM mkt_pedidos WHERE ext_pedido_id = '3000001'`)
	expect(t, x.c.do("POST", "/v1/canais/pedidos/etiquetas/"+lote+"/impressas", nil), 200)
	if textoSQL(t, x.h, `SELECT etiqueta_impressa_em::text FROM mkt_pedidos WHERE ext_pedido_id = '3000001'`) != primeira {
		t.Fatal("marcar de novo não muda a data")
	}
	if n, _ := x.etiquetas(t, "situacao=impressas"); n != 2 {
		t.Fatalf("impressas: %d", n)
	}

	// já impresso: fica de fora, a menos que peça para reimprimir
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{ids[0]}})
	expect(t, r, 200)
	if len(r.M()["lotes"].([]any)) != 0 || falhasPor(t, r.M())["3000001"]["codigo"] != "ja_impressa" {
		t.Fatalf("pedido impresso não entra sem reimprimir: %v", r.M())
	}
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{ids[0]}, "reimprimir": true})
	expect(t, r, 200)
	if len(r.M()["lotes"].([]any)) != 1 {
		t.Fatalf("reimprimir gera de novo: %v", r.M())
	}

	// ZPL: texto para a impressora térmica; o ML devolve ZIP e o Nitrous entrega o texto
	x.mundo.DefinirEnvio("S3000003", "ready_to_ship", "ready_to_print") // a NF-e foi enviada, o ML liberou
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{ids[2]}, "formato": "zpl"})
	expect(t, r, 200)
	lz := r.M()["lotes"].([]any)[0].(map[string]any)
	z := x.c.do("GET", "/v1/canais/pedidos/etiquetas/"+lz["id"].(string)+"/arquivo", nil)
	expect(t, z, 200)
	if lz["formato"] != "zpl" || !bytes.Contains(z.Body, []byte("^XA")) || !strings.Contains(z.Header.Get("Content-Type"), "text/plain") || !strings.HasSuffix(lz["nome"].(string), ".zpl") {
		t.Fatalf("ZPL: %v %q %v", lz, z.Body, z.Header)
	}
	if st := textoSQL(t, x.h, `SELECT etiqueta_erro FROM mkt_pedidos WHERE ext_pedido_id = '3000003'`); st != "" {
		t.Fatalf("o erro some quando a etiqueta sai: %q", st)
	}

	// falha passageira do canal: vale repetir, e a repetição funciona
	x.mundo.FalharProximas(1)
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{ids[1]}, "reimprimir": true, "formato": "zpl"})
	expect(t, r, 200)
	if f := falhasPor(t, r.M())["3000002"]; f == nil || f["repetir"] != true || f["codigo"] != "canal" || len(r.M()["lotes"].([]any)) != 0 {
		t.Fatalf("indisponibilidade do canal: %v", r.M())
	}
	r = x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{ids[1]}, "reimprimir": true, "formato": "zpl"})
	expect(t, r, 200)
	if len(r.M()["lotes"].([]any)) != 1 || len(r.M()["falhas"].([]any)) != 0 {
		t.Fatalf("a nova tentativa funciona: %v", r.M())
	}

	// validações
	expect(t, x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{}}), 422)
	expect(t, x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": ids[:1], "formato": "png"}), 422)
	expect(t, x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": []string{uuid.NewString()}}), 404)
	expect(t, x.c.do("GET", "/v1/canais/pedidos/etiquetas?situacao=x", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais/pedidos/etiquetas?de=ontem", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais/pedidos/etiquetas/"+uuid.NewString()+"/arquivo", nil), 404)
	// período e canal
	if n, _ := x.etiquetas(t, "de=2000-01-01&ate=2000-01-02"); n != 0 {
		t.Fatalf("filtro de período: %d", n)
	}
	if n, _ := x.etiquetas(t, "de=2000-01-01&canal=ml"); n != 4 {
		t.Fatalf("filtro de canal e data: %d", n)
	}
	if n, _ := x.etiquetas(t, "canal=shopee"); n != 0 {
		t.Fatalf("filtro de canal: %d", n)
	}
	// arquivo vencido
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_etiquetas_lotes SET expira_em = now() - interval '1 minute' WHERE id = $1`, lote)
	expect(t, x.c.do("GET", "/v1/canais/pedidos/etiquetas/"+lote+"/arquivo", nil), 409)
}

func TestCanaisSeparacaoAgrupaPorProdutoELoja(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Separacao", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	cam := x.produto(t, conta, "Camiseta", "CAM-01", "50", "60", "MLB1")
	x.produto(t, conta, "Boné", "BONE-01", "50", "40", "MLB2")
	x.mundo.AdicionarAnuncio(anuncioFake("MLB-NOVO", "NOVO-01", "10", 5))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.mundo.AdicionarPedido(pedidoML("3100001", "pago", "MLB1", "CAM-01", 2, "60", "0", cpfComprador))
	x.mundo.AdicionarPedido(pedidoML("3100002", "pago", "MLB1", "CAM-01", 3, "60", "0", cpfComprador))
	x.mundo.AdicionarPedido(pedidoML("3100003", "pago", "MLB2", "BONE-01", 1, "40", "0", cpfComprador))
	x.mundo.AdicionarPedido(pedidoML("3100004", "pago", "MLB-NOVO", "NOVO-01", 4, "10", "0", cpfComprador)) // sem vínculo
	x.importarPedidos(t, conta)
	ids := []string{x.idDe(t, "3100001"), x.idDe(t, "3100002"), x.idDe(t, "3100003"), x.idDe(t, "3100004")}

	r := x.c.do("POST", "/v1/canais/pedidos/separacao", map[string]any{"pedido_ids": ids})
	expect(t, r, 200)
	var l struct {
		Itens []struct {
			ItemID       *string `json:"item_id"`
			Codigo, Nome string
			Loja         string
			Qtd, Pacotes int
			Vinculado    bool
		}
		Pacotes []struct {
			ExtPedidoID string `json:"ext_pedido_id"`
			Itens       []struct{ Codigo, Nome string }
		}
		TotalUnidades int `json:"total_unidades"`
		SemVinculo    int `json:"sem_vinculo"`
	}
	r.JSON(&l)
	if len(l.Itens) != 3 || len(l.Pacotes) != 4 || l.TotalUnidades != 10 || l.SemVinculo != 1 {
		t.Fatalf("lista: %s", r.Body)
	}
	porCod := map[string]int{}
	for _, i := range l.Itens {
		porCod[i.Codigo] = i.Qtd
		if i.Loja == "" {
			t.Fatalf("o local (loja) vem em toda linha: %+v", i)
		}
		if i.Codigo == "CAM-01" && (i.Qtd != 5 || i.Pacotes != 2 || !i.Vinculado || i.ItemID == nil || *i.ItemID != cam || i.Nome != "Camiseta") {
			t.Fatalf("a camiseta soma 2 pedidos (5 unidades): %+v", i)
		}
		if i.Codigo == "NOVO-01" && (i.Vinculado || i.Qtd != 4) {
			t.Fatalf("anúncio sem vínculo aparece marcado: %+v", i)
		}
	}
	if porCod["BONE-01"] != 1 {
		t.Fatalf("itens: %v", porCod)
	}
	pdf := x.c.do("POST", "/v1/canais/pedidos/separacao/pdf", map[string]any{"pedido_ids": ids})
	expect(t, pdf, 200)
	if !bytes.HasPrefix(pdf.Body, []byte("%PDF")) || !strings.Contains(pdf.Header.Get("Content-Disposition"), "separacao-") {
		t.Fatalf("PDF da lista: %q %v", pdf.Body[:min(20, len(pdf.Body))], pdf.Header)
	}
	// pedido cancelado fica de fora
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_pedidos SET cancelado_em = now() WHERE ext_pedido_id = '3100003'`)
	r = x.c.do("POST", "/v1/canais/pedidos/separacao", map[string]any{"pedido_ids": ids})
	expect(t, r, 200)
	r.JSON(&l)
	if len(l.Pacotes) != 3 || l.TotalUnidades != 9 {
		t.Fatalf("o cancelado sai da lista: %s", r.Body)
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/separacao", map[string]any{"pedido_ids": []string{}}), 422)
	expect(t, x.c.do("POST", "/v1/canais/pedidos/separacao", map[string]any{"pedido_ids": []string{uuid.NewString()}}), 404)
}

func TestCanaisEtiquetasPermissoesIsolamentoEMCP(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Etiquetas Perm", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("3200001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	id := x.idDe(t, "3200001")
	corpo := map[string]any{"pedido_ids": []string{id}}
	r := x.c.do("POST", "/v1/canais/pedidos/etiquetas", corpo)
	expect(t, r, 200)
	lote := r.M()["lotes"].([]any)[0].(map[string]any)["id"].(string)

	sem, _ := usuarioNoGrupo(t, x.h, x.c, "Sem etiquetas", []string{})
	ver, _ := usuarioNoGrupo(t, x.h, x.c, "Ver etiquetas", []string{"canais.ver", "canais.pedidos.ver"})
	eti, _ := usuarioNoGrupo(t, x.h, x.c, "Etiquetar", []string{"canais.ver", "canais.pedidos.ver", "canais.pedidos.etiquetar"})
	for nome, rq := range map[string]resp{
		"listar-sem":    sem.do("GET", "/v1/canais/pedidos/etiquetas", nil),
		"separacao":     sem.do("POST", "/v1/canais/pedidos/separacao", corpo),
		"separacao-sem": sem.do("POST", "/v1/canais/pedidos/separacao/pdf", corpo),
		"gerar-ver":     ver.do("POST", "/v1/canais/pedidos/etiquetas", corpo),
		"baixar-ver":    ver.do("GET", "/v1/canais/pedidos/etiquetas/"+lote+"/arquivo", nil),
		"marcar-ver":    ver.do("POST", "/v1/canais/pedidos/etiquetas/"+lote+"/impressas", nil),
	} {
		if rq.Status != 403 {
			t.Fatalf("%s deveria dar 403: %d %s", nome, rq.Status, rq.Body)
		}
	}
	expect(t, ver.do("GET", "/v1/canais/pedidos/etiquetas", nil), 200)
	expect(t, ver.do("POST", "/v1/canais/pedidos/separacao", corpo), 200)
	expect(t, eti.do("GET", "/v1/canais/pedidos/etiquetas/"+lote+"/arquivo", nil), 200)
	expect(t, eti.do("POST", "/v1/canais/pedidos/etiquetas/"+lote+"/impressas", nil), 200)

	// loja sem acesso: o pedido de uma conta de outra loja não entra nem aparece
	loja := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Etiquetas"})
	expect(t, loja, 201)
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, loja.M()["id"])
	if n, _ := (&cenarioPedidos{cenarioML: &cenarioML{c: eti}}).etiquetas(t, ""); n != 0 {
		t.Fatalf("quem não acessa a loja não vê o pedido: %d", n)
	}
	expect(t, eti.do("POST", "/v1/canais/pedidos/etiquetas", corpo), 403)
	expect(t, eti.do("GET", "/v1/canais/pedidos/etiquetas/"+lote+"/arquivo", nil), 403)
	expect(t, eti.do("POST", "/v1/canais/pedidos/separacao", corpo), 403)
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, x.loja)

	// outra empresa: nem enxerga, nem mexe
	outra := x.h.outraEmpresaCanais(t, "Canais Etiquetas Outra", nil)
	expect(t, outra.c.do("POST", "/v1/canais/pedidos/etiquetas", corpo), 404)
	expect(t, outra.c.do("POST", "/v1/canais/pedidos/separacao", corpo), 404)
	expect(t, outra.c.do("GET", "/v1/canais/pedidos/etiquetas/"+lote+"/arquivo", nil), 404)
	expect(t, outra.c.do("POST", "/v1/canais/pedidos/etiquetas/"+lote+"/impressas", nil), 404)
	if n, _ := (&cenarioPedidos{cenarioML: &cenarioML{c: outra.c}}).etiquetas(t, ""); n != 0 {
		t.Fatal("a outra empresa não vê pedidos para etiquetar")
	}

	// MCP: leitura (listar e lista de separação) e a recusa de gerar/marcar com a chave só de leitura
	leit := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura etiquetas", "escopos": []string{"mcp:read"}})
	expect(t, leit, 201)
	ctx := context.Background()
	sl, err := mcpSession(t, x.h, leit.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sl.Close()
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_pedidos_etiquetas_canais", Arguments: map[string]any{"situacao": "impressas"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "3200001") {
		t.Fatalf("listar_pedidos_etiquetas_canais: %v %+v", err, res)
	}
	res, err = sl.CallTool(ctx, &mcp.CallToolParams{Name: "lista_separacao_canais", Arguments: map[string]any{"pedido_ids": []string{id}}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "CAM-01") {
		t.Fatalf("lista_separacao_canais: %v %+v", err, res)
	}
	for _, nome := range []string{"gerar_etiquetas_canais", "marcar_etiquetas_impressas_canais"} {
		if res, _ = sl.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: map[string]any{"pedido_ids": []string{id}, "lote_id": lote}}); res != nil && !res.IsError {
			t.Fatalf("%s não pode rodar com a chave só de leitura", nome)
		}
	}
}

// CV-10, revisão: arquivo grande demais, expurgo periódico, cache que não esconde «já impressa» e chamadas simultâneas.
func TestCanaisEtiquetasLimitesCacheEConcorrencia(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Etiquetas Limites", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "50", "60", "MLB1")
	for _, ext := range []string{"3100001", "3100002", "3100003"} {
		x.mundo.AdicionarPedido(pedidoML(ext, "pago", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	}
	x.importarPedidos(t, conta)
	ids := []string{x.idDe(t, "3100001"), x.idDe(t, "3100002"), x.idDe(t, "3100003")}
	gerar := func(sel []string) resp {
		r := x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": sel})
		expect(t, r, 200)
		return r
	}

	// acima de 16 MB: nada é guardado e cada pedido recebe o motivo
	x.mundo.EtiquetaGrande(17 << 20)
	r := gerar(ids[:1])
	if len(r.M()["lotes"].([]any)) != 0 || falhasPor(t, r.M())["3100001"] == nil {
		t.Fatalf("arquivo acima de 16 MB deveria falhar: %v", r.M())
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_etiquetas_lotes`) != 0 {
		t.Fatal("nada deveria ser gravado")
	}
	x.mundo.EtiquetaGrande(0)

	// chamadas iguais ao mesmo tempo: um arquivo só, uma chamada ao canal
	antes := len(x.mundo.EnviosEtiquetados())
	var wg sync.WaitGroup
	lotes := make([]string, 4)
	for i := range lotes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rr := x.c.do("POST", "/v1/canais/pedidos/etiquetas", map[string]any{"pedido_ids": ids[1:]})
			if rr.Status == 200 {
				if l, ok := rr.M()["lotes"].([]any); ok && len(l) == 1 {
					lotes[i] = l[0].(map[string]any)["id"].(string)
				}
			}
		}()
	}
	wg.Wait()
	for _, l := range lotes {
		if l == "" || l != lotes[0] {
			t.Fatalf("todas devem receber o mesmo arquivo: %v", lotes)
		}
	}
	if n := len(x.mundo.EnviosEtiquetados()) - antes; n != 1 {
		t.Fatalf("uma só chamada ao canal, vieram %d", n)
	}

	// pedido já impresso: o cache de 2 minutos não esconde o motivo
	expect(t, x.c.do("POST", "/v1/canais/pedidos/etiquetas/"+lotes[0]+"/impressas", nil), 200)
	r = gerar(ids[1:])
	if len(r.M()["lotes"].([]any)) != 0 || falhasPor(t, r.M())["3100002"]["codigo"] != "ja_impressa" {
		t.Fatalf("seleção com pedido impresso deve informar ja_impressa: %v", r.M())
	}

	// expurgo periódico apaga o arquivo vencido
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_etiquetas_lotes SET expira_em = now() - interval '1 minute'`)
	if err := x.h.app.Canais.Expurgar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_etiquetas_lotes`) != 0 {
		t.Fatal("o expurgo deveria apagar os arquivos vencidos")
	}
}
