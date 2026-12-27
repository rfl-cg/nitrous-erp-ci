package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
)

// Substituir usa os mesmos ganchos da emissão: a resposta da Sefin à DPS substituta também pode se perder ou vir rejeitada.
func (e *emissorFalso) Substituir(ctx context.Context, n fiscal.DPS, s fiscal.SubstituicaoNFSe) (fiscal.RetornoNFSe, error) {
	r, err := e.Simulado.Substituir(ctx, n, s)
	if e.aposEmitir != nil {
		return e.aposEmitir(r, err)
	}
	return r, err
}

func ligarSubstituicao(t *testing.T, c *client, ligada bool) {
	t.Helper()
	r := c.do("PUT", "/v1/fiscal/nfse/substituicao", map[string]any{"ligada": ligada})
	expect(t, r, 200)
	if r.M()["substituicao"] != ligada {
		t.Fatalf("substituição: %s", r.Body)
	}
}

func notaEmitida(t *testing.T, c *client, x cenarioFiscal) string {
	t.Helper()
	id := novaNota(t, c, x, nil)
	r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("emitir: %s", r.Body)
	}
	return id
}

var motivoDaTroca = map[string]any{"motivo": "99", "justificativa": "Valor do serviço informado errado"}

func substituirNota(t *testing.T, c *client, id string) string {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/nfse/"+id+"/substituir", motivoDaTroca)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestNFSeSubstituicao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Substituicao")
	x := montarNFSe(t, c)
	original := notaEmitida(t, c, x)

	// Desligada por padrão: nada muda e a rota recusa.
	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["substituicao"] != false {
		t.Fatalf("a substituição nasce desligada: %s", r.Body)
	}
	if n := lerNotaNFSe(t, c, original); n["pode_substituir"] == true {
		t.Fatalf("desligada não oferece a substituição: %v", n)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", motivoDaTroca), 409)

	// Só o administrador liga, nem quem tem todas as permissões fiscais.
	fiscalista, _ := usuarioNoGrupo(t, h, c, "Fiscalista NFSe", []string{"fiscal.nfse.ver", "fiscal.nfse.criar", "fiscal.nfse.editar", "fiscal.nfse.emitir", "fiscal.certificado.ver"})
	expect(t, fiscalista.do("PUT", "/v1/fiscal/nfse/substituicao", map[string]any{"ligada": true}), 403)
	ligarSubstituicao(t, c, true)
	// salvar as configurações de sempre não desliga
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50})), 200)
	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["substituicao"] != true {
		t.Fatalf("salvar as configurações desligou a substituição: %s", r.Body)
	}

	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", map[string]any{"motivo": "07"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", map[string]any{"motivo": "99"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", map[string]any{"motivo": "01", "justificativa": "curta"}), 422)
	rascunho := novaNota(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+rascunho+"/substituir", motivoDaTroca), 409)

	// Criar a substituta não transmite nada: a original segue aprovada.
	nova := substituirNota(t, c, original)
	n := lerNotaNFSe(t, c, nova)
	if n["status"] != "aberta" || n["substitui"].(map[string]any)["id"] != original || n["substituicao_motivo"] != "99" {
		t.Fatalf("substituta: %v", n)
	}
	o := lerNotaNFSe(t, c, original)
	if o["status"] != "aprovada" || o["pode_substituir"] == true || o["substituida_por"].(map[string]any)["id"] != nova {
		t.Fatalf("original com substituta em rascunho: %v", o)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", motivoDaTroca), 409) // uma substituta só

	r := c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("emitir a substituta: %s", r.Body)
	}
	xml := string(c.do("GET", "/v1/fiscal/nfse/"+nova+"/xml", nil).Body)
	for _, parte := range []string{"<subst>", "<chSubstda>" + o["chave"].(string) + "</chSubstda>", "<cMotivo>99</cMotivo>", "Valor do serviço informado errado"} {
		if !strings.Contains(xml, parte) {
			t.Fatalf("o XML da substituta não traz %q: %.900s", parte, xml)
		}
	}
	o = lerNotaNFSe(t, c, original)
	if o["status"] != "cancelada" || !strings.Contains(o["motivo_cancelamento"].(string), "Substituída pela") || o["substituida_por"].(map[string]any)["status"] != "aprovada" {
		t.Fatalf("original depois da troca: %v", o)
	}
	var eventos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao IN ('substituicao_iniciada','substituida')`, original).Scan(&eventos); err != nil || eventos != 2 {
		t.Fatalf("histórico da original: %d, %v", eventos, err)
	}
	// Para webhooks e automações a original deixou de valer, como num cancelamento.
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE tipo = 'nota.cancelada' AND agregado_id = $1`, original); n != 1 {
		t.Fatalf("evento «nota cancelada» da original: %d", n)
	}
	d := c.do("GET", "/v1/fiscal/nfse/"+original+"/danfse", nil)
	expect(t, d, 200)
	if !strings.Contains(string(d.Body), `aria-hidden="true">SUBSTITUÍDA</div>`) || strings.Contains(string(d.Body), `aria-hidden="true">CANCELADA</div>`) {
		t.Fatalf("DANFSe da substituída: %.400s", d.Body)
	}

	// Outra empresa não alcança a nota nem a loja.
	outra, _ := h.empresa("NFSe Substituicao B")
	montarNFSe(t, outra)
	ligarSubstituicao(t, outra, true)
	expect(t, outra.do("POST", "/v1/fiscal/nfse/"+nova+"/substituir", motivoDaTroca), 404)
	expect(t, outra.do("PUT", "/v1/fiscal/nfse/substituicao?loja_id="+x.b.loja, map[string]any{"ligada": false}), 404)

	// Desligar depois de criar o rascunho também segura a emissão.
	outraOriginal := notaEmitida(t, c, x)
	pendente := substituirNota(t, c, outraOriginal)
	ligarSubstituicao(t, c, false)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+pendente+"/emitir", nil), 409)
	if o = lerNotaNFSe(t, c, outraOriginal); o["status"] != "aprovada" {
		t.Fatalf("a original não podia mudar: %v", o)
	}
}

// Resposta perdida e rejeição na substituta seguem o caminho da emissão: nada é cancelado antes de a Sefin autorizar.
func TestNFSeSubstituicaoRespostaPerdidaERejeicao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Troca Perdida")
	x := montarNFSe(t, c)
	em := &emissorFalso{Simulado: &nfse.Simulado{}}
	h.app.NFSe.ComEmissor(em)
	ligarSubstituicao(t, c, true)

	original := notaEmitida(t, c, x)
	nova := substituirNota(t, c, original)
	em.aposEmitir = perdida
	r := c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "enviando" || lerNotaNFSe(t, c, original)["status"] != "aprovada" {
		t.Fatalf("resposta perdida: %s", r.Body)
	}
	// enquanto a resposta não chega, a original não se cancela por fora
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 409)
	em.aposEmitir = nil
	r = c.do("POST", "/v1/fiscal/nfse/"+nova+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" || lerNotaNFSe(t, c, original)["status"] != "cancelada" {
		t.Fatalf("consulta da substituta: %s", r.Body)
	}

	original = notaEmitida(t, c, x)
	nova = substituirNota(t, c, original)
	em.aposEmitir = rejeitada
	r = c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "reprovada" || lerNotaNFSe(t, c, original)["status"] != "aprovada" {
		t.Fatalf("rejeição: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", motivoDaTroca), 409) // a reprovada se corrige, não se repete
}

// A venda passa para a substituta só quando a Sefin autoriza.
func TestNFSeSubstituicaoMantemAVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Troca Venda")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	ligarSubstituicao(t, c, true)
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Manutenção mensal", "custo": "50", "valor_venda": "300,00", "lojas": []map[string]any{{"loja_id": x.b.loja}},
		"fiscal_servico": map[string]any{"codigo_tributacao": "010101", "iss": "5"}})
	expect(t, r, 201)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "1"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	original := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/emitir", nil), 200)

	nova := substituirNota(t, c, original)
	if n := lerNotaNFSe(t, c, nova); n["pedido_id"] != nil {
		t.Fatalf("o rascunho não toma a venda: %v", n)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil), 200)
	if n := lerNotaNFSe(t, c, nova); n["pedido_id"] != venda || n["origem"] != "venda" {
		t.Fatalf("a venda passa para a substituta: %v", n)
	}
	// pedir a nota da venda de novo devolve a substituta
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	if r.M()["id"] != nova {
		t.Fatalf("nota ativa da venda: %s", r.Body)
	}
}

// Pelo MCP, substituir só vale depois da aprovação, e emitir a substituta, mesmo com a classe liberada, vira pedido que diz qual nota
// será cancelada.
func TestMCPNFSeSubstituicao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP Troca")
	x := montarNFSe(t, c)
	ligarSubstituicao(t, c, true)
	original := notaEmitida(t, c, x)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	escrita := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()

	res, err := escrita.CallTool(ctx, &mcp.CallToolParams{Name: "substituir_nfse", Arguments: map[string]any{"id": original, "motivo": "99", "justificativa": "Valor do serviço informado errado"}})
	if err != nil {
		t.Fatal(err)
	}
	if n := lerNotaNFSe(t, c, original); n["substituida_por"] != nil {
		t.Fatalf("substituir pelo MCP não vale sem aprovação: %s / %v", textoMCP(res), n)
	}
	nova := substituirNota(t, c, original)
	res, err = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_nfse", Arguments: map[string]any{"id": nova}})
	if err != nil {
		t.Fatal(err)
	}
	if n := lerNotaNFSe(t, c, original); res.IsError || n["status"] != "aprovada" || lerNotaNFSe(t, c, nova)["status"] != "aberta" {
		t.Fatalf("emitir a substituta pelo MCP não vale sem aprovação: %s / %v", textoMCP(res), n)
	}
	var pedido, titulo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id, titulo FROM mcp_aprovacoes WHERE ferramenta = 'emitir_nfse' AND estado = 'pendente'`).Scan(&pedido, &titulo); err != nil {
		t.Fatalf("pedido de emissão: %v (%s)", err, textoMCP(res))
	}
	numero := lerNotaNFSe(t, c, original)["numero_nfse"].(string)
	if !strings.Contains(titulo, "CANCELAR") || !strings.Contains(titulo, "NFS-e nº "+numero) {
		t.Fatalf("o pedido não diz o que será cancelado: %q", titulo)
	}
	aprovarPedidoMCP(t, c, pedido)
	if lerNotaNFSe(t, c, original)["status"] != "cancelada" || lerNotaNFSe(t, c, nova)["status"] != "aprovada" {
		t.Fatalf("aprovado: %v / %v", lerNotaNFSe(t, c, original), lerNotaNFSe(t, c, nova))
	}
}

// Quem não alcança a loja da substituta não abre o pedido de emissão, nem descobre o número da nota que seria cancelada.
func TestMCPNFSeSubstitutaDeOutraLoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP Outra Loja")
	x := montarNFSe(t, c)
	ligarSubstituicao(t, c, true)
	nova := substituirNota(t, c, notaEmitida(t, c, x))
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Sul", "cnpj": "62111444000151"})
	expect(t, r, 201)
	deFora := usuarioComLojas(t, h, c, "Só a filial", todasPermissoesCatalogo(), []string{r.M()["id"].(string)})
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	res, err := h.sessaoMCP(t, deFora, "mcp:read", "mcp:write").CallTool(context.Background(), &mcp.CallToolParams{Name: "emitir_nfse", Arguments: map[string]any{"id": nova}})
	if err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM mcp_aprovacoes WHERE ferramenta = 'emitir_nfse'`); !res.IsError || n != 0 {
		t.Fatalf("pedido de outra loja: %d / %s", n, textoMCP(res))
	}
}

// emissorSemSaida falha antes de abrir a conexão, como um disco cheio ao validar a DPS.
type emissorSemSaida struct{ *nfse.Simulado }

func (emissorSemSaida) Emitir(context.Context, fiscal.DPS) (fiscal.RetornoNFSe, error) {
	return fiscal.RetornoNFSe{}, nfse.ErroAntesDoEnvio{Causa: errors.New("sem espaço para validar a DPS")}
}

// O que não chega a sair do servidor nunca deixa a nota «enviando».
func TestNFSeNadaFicaPresoAntesDoEnvio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Presa")
	x := montarNFSe(t, c)
	ligarSubstituicao(t, c, true)
	original := notaEmitida(t, c, x)

	// Justificativa com quebra de linha e pontuação de celular: vira uma linha em Latin-1 e a DPS passa no XSD oficial.
	r := c.do("POST", "/v1/fiscal/nfse/"+original+"/substituir", map[string]any{"motivo": "99", "justificativa": "Valor errado:\nsaiu o preço – antigo, ’conforme’ o pedido"})
	expect(t, r, 201)
	nova := r.M()["id"].(string)
	if j := r.M()["substituicao_justificativa"]; j != "Valor errado: saiu o preço - antigo, 'conforme' o pedido" {
		t.Fatalf("justificativa: %q", j)
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil)
	expect(t, r, 200)
	var dps string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml_dps FROM notas_servico WHERE id = $1`, nova).Scan(&dps); err != nil {
		t.Fatal(err)
	}
	if err := nfse.ValidarXSD(context.Background(), fiscal.Homologacao, "DPS_v1.01.xsd", []byte(dps), ""); err != nil {
		t.Fatalf("a DPS da substituta não passa no XSD: %v\n%s", err, dps)
	}
	emitida := nova
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+emitida+"/substituir", map[string]any{"motivo": "99", "justificativa": "Valor do serviço errado 👍 de novo"}), 422)

	// O mesmo na emissão comum: o campo que o XSD recusa é apontado e a nota continua aberta para corrigir.
	id := novaNota(t, c, x, map[string]any{"informacoes": "Obra – fase 2"})
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "informações complementares") || lerNotaNFSe(t, c, id)["status"] != "aberta" {
		t.Fatalf("texto fora do leiaute: %s / %v", r.Body, lerNotaNFSe(t, c, id))
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfse/"+id, notaServicoBody(x, map[string]any{"informacoes": "Obra - fase 2"})), 200)

	// Falha local depois de «enviando»: a nota volta como estava.
	h.app.NFSe.ComEmissor(emissorSemSaida{&nfse.Simulado{}})
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 422)
	if n := lerNotaNFSe(t, c, id); n["status"] != "aberta" || !strings.Contains(n["motivo"].(string), "Nada foi enviado") {
		t.Fatalf("falha antes do envio: %v", n)
	}
	h.app.NFSe.ComEmissor(&nfse.Simulado{})
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("emitir depois: %s", r.Body)
	}
}

// Volta de imagem: o código anterior não escreve <subst>. O banco recusa a substituta «enviando» sem o grupo, então nada é enviado.
func TestNFSeSubstitutaNaoSaiSemSubst(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Volta")
	x := montarNFSe(t, c)
	ligarSubstituicao(t, c, true)
	nova := substituirNota(t, c, notaEmitida(t, c, x))
	// o UPDATE do código anterior, antes de chamar a Sefin
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_servico SET status = 'enviando', id_dps = 'DPS1', xml_dps = '<DPS><infDPS/></DPS>' WHERE id = $1`, nova)
	if err == nil || !strings.Contains(err.Error(), "notas_servico_substituta_com_subst") {
		t.Fatalf("a substituta sem <subst> passou: %v", err)
	}
}

func TestLinkPublicoNFSe(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Link")
	x := montarNFSe(t, c)
	rascunho := novaNota(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+rascunho+"/link/envio", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+rascunho+"/link", nil), 409)

	id := notaEmitida(t, c, x)
	base := "/v1/fiscal/nfse/" + id
	enviar := func() (situacaoLink, string) {
		r := c.do("POST", base+"/link/envio", nil)
		expect(t, r, 200)
		var s situacaoLink
		r.JSON(&s)
		i := strings.Index(s.Link, "/v1/publico/nfse/")
		if i < 0 || !strings.HasSuffix(s.Link, "/danfse") {
			t.Fatalf("link: %+v", s)
		}
		return s, s.Link[i:]
	}
	s, caminho := enviar()
	if s.Situacao != "ativo" || s.ValeAte == "" {
		t.Fatalf("link: %+v", s)
	}
	r := h.anon().do("GET", caminho, nil)
	expect(t, r, 200)
	if !strings.HasPrefix(string(r.Body), "%PDF") || !strings.Contains(r.Header.Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("DANFSe público: %v %.40s", r.Header, r.Body)
	}
	if got := linkDe(t, c, "GET", base); got.Situacao != "ativo" || got.Link != s.Link {
		t.Fatalf("estado do link: %+v", got)
	}

	// quem só consulta vê o link, mas não envia nem cancela
	leitor, _ := usuarioNoGrupo(t, h, c, "Leitor NFSe", []string{"fiscal.nfse.ver"})
	expect(t, leitor.do("GET", base+"/link", nil), 200)
	expect(t, leitor.do("POST", base+"/link/envio", nil), 403)
	expect(t, leitor.do("DELETE", base+"/link", nil), 403)
	outra, _ := h.empresa("NFSe Link B")
	for _, p := range [][2]string{{"GET", base + "/link"}, {"POST", base + "/link"}, {"DELETE", base + "/link"}, {"POST", base + "/link/envio"}} {
		expect(t, outra.do(p[0], p[1], nil), 404)
	}

	// cancelado e vencido respondem como um endereço que nunca existiu
	const nada = "/v1/publico/nfse/zzzzzzzzzzzzzzzzzzzzzzzzzz/danfse"
	linkDe(t, c, "DELETE", base)
	semLink(t, h, caminho, nada, "Comercial Serra")
	_, novo := enviar()
	if novo == caminho {
		t.Fatal("o link cancelado não volta")
	}
	sqlLink(t, h, `UPDATE links_publicos SET expira_em = now() - interval '2 days' WHERE nota_servico_id = $1`, id)
	semLink(t, h, novo, nada, "Comercial Serra")
}

func TestNFSeImpressaoEExportacaoEmLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Lote")
	x := montarNFSe(t, c)
	a, b := notaEmitida(t, c, x), notaEmitida(t, c, x)
	rascunho := novaNota(t, c, x, nil)

	r := c.do("POST", "/v1/fiscal/nfse/danfse/pdf", map[string]any{"ids": []string{a, b, a}})
	expect(t, r, 200)
	if !strings.HasPrefix(string(r.Body), "%PDF") {
		t.Fatalf("pdf do lote: %.40s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/danfse/pdf", map[string]any{"ids": []string{a, rascunho}}), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfse/danfse/pdf", map[string]any{"ids": []string{}}), 422)

	arquivos := func(ids ...string) []string {
		r := c.do("POST", "/v1/fiscal/nfse/xmls", map[string]any{"ids": ids})
		expect(t, r, 200)
		z, err := zip.NewReader(bytes.NewReader(r.Body), int64(len(r.Body)))
		if err != nil {
			t.Fatal(err)
		}
		var nomes []string
		for _, f := range z.File {
			nomes = append(nomes, f.Name)
		}
		return nomes
	}
	if n := arquivos(a, b); len(n) != 2 || !strings.HasPrefix(n[0], "NFSe-") || !strings.HasSuffix(n[0], ".xml") {
		t.Fatalf("zip: %v", n)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+a+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 200)
	if n := arquivos(a, b); len(n) != 3 || !strings.Contains(strings.Join(n, " "), "-cancelada.xml") {
		t.Fatalf("a cancelada leva o XML do evento e o nome diz que foi cancelada: %v", n)
	}
	ligarSubstituicao(t, c, true)
	nova := substituirNota(t, c, b)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil), 200)
	if n := arquivos(b, nova); len(n) != 2 || !strings.Contains(strings.Join(n, " "), "-substituida.xml") {
		t.Fatalf("a substituída é reconhecida pelo nome: %v", n)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/xmls", map[string]any{"ids": []string{b, rascunho}}), 409)

	leitor, _ := usuarioNoGrupo(t, h, c, "Leitor Lote NFSe", []string{"fiscal.nfse.ver"})
	expect(t, leitor.do("POST", "/v1/fiscal/nfse/xmls", map[string]any{"ids": []string{b}}), 403)
	outra, _ := h.empresa("NFSe Lote B")
	expect(t, outra.do("POST", "/v1/fiscal/nfse/xmls", map[string]any{"ids": []string{b}}), 404)
	expect(t, outra.do("POST", "/v1/fiscal/nfse/danfse/pdf", map[string]any{"ids": []string{b}}), 404)
}

// Dados de obra (construção civil): desligados por padrão; ligados pelo administrador, entram na DPS e são cobrados nos códigos
// em que a Sefin os exige (E0370).
func TestNFSeObra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Obra")
	x := montarNFSe(t, c)
	obra := map[string]any{"cep": "01001-000", "logradouro": "Praça da Sé", "numero": "1", "bairro": "Sé"}
	reforma := map[string]any{"codigo_tributacao": "070501"}
	comObra := map[string]any{"codigo_tributacao": "070501", "obra": obra}

	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["obra"] != false {
		t.Fatalf("a obra nasce desligada: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, comObra)), 422)
	antes := novaNota(t, c, x, reforma)
	if a := lerNotaNFSe(t, c, antes)["avisos"]; strings.Contains(strings.Join(anyStrings(a), "|"), "obra") {
		t.Fatalf("desligada não cobra nada: %v", a)
	}

	fiscalista, _ := usuarioNoGrupo(t, h, c, "Fiscalista Obra", []string{"fiscal.nfse.ver", "fiscal.nfse.editar", "fiscal.certificado.ver"})
	expect(t, fiscalista.do("PUT", "/v1/fiscal/nfse/obra", map[string]any{"ligada": true}), 403)
	r := c.do("PUT", "/v1/fiscal/nfse/obra", map[string]any{"ligada": true})
	expect(t, r, 200)
	if r.M()["obra"] != true || r.M()["substituicao"] != false {
		t.Fatalf("ligar a obra: %s", r.Body)
	}

	// ligada: o código de construção cobra a obra, os outros a recusam
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+antes+"/emitir", nil), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"obra": obra})), 422)
	id := novaNota(t, c, x, comObra)
	if n := lerNotaNFSe(t, c, id); n["obra"].(map[string]any)["cep"] != "01001000" {
		t.Fatalf("obra gravada: %v", n)
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/duplicar", nil)
	expect(t, r, 201)
	if r.M()["obra"] == nil {
		t.Fatalf("a cópia leva a obra: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	xml := string(c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil).Body)
	if !strings.Contains(xml, "<obra><end><CEP>01001000</CEP><xLgr>Praça da Sé</xLgr><nro>1</nro><xBairro>Sé</xBairro></end></obra>") {
		t.Fatalf("obra no XML: %.900s", xml)
	}

	// o caractere que o XSD recusa no endereço da obra é apontado pelo campo
	curvo := novaNota(t, c, x, map[string]any{"codigo_tributacao": "070501", "obra": map[string]any{"cep": "01001-000", "logradouro": "Rua D’Ávila", "numero": "1", "bairro": "Sé"}})
	r = c.do("POST", "/v1/fiscal/nfse/"+curvo+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "endereço da obra") {
		t.Fatalf("endereço da obra fora do leiaute: %s", r.Body)
	}

	// desligada depois: a cópia sai sem a obra
	expect(t, c.do("PUT", "/v1/fiscal/nfse/obra", map[string]any{"ligada": false}), 200)
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/duplicar", nil)
	expect(t, r, 201)
	if r.M()["obra"] != nil {
		t.Fatalf("desligada: %s", r.Body)
	}
}
