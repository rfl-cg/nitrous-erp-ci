package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // a miniatura sai em JPEG
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/anexo"
)

// Linha de produto (26/12/2026): toda resposta que tem linha de produto traz `foto_id`, a foto principal. Sem foto, o campo não vem; a
// variação sem foto própria usa a do produto pai; e nada disso atravessa empresas.

// fotosNaResposta percorre a resposta e devolve, para cada objeto que aponta um dos itens pela chave, o foto_id que veio («» sem foto).
func fotosNaResposta(v any, chave string, itens map[string]string, achou map[string][]string) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			fotosNaResposta(e, chave, itens, achou)
		}
	case map[string]any:
		if id, _ := x[chave].(string); id != "" {
			if _, ok := itens[id]; ok {
				foto, _ := x["foto_id"].(string)
				achou[id] = append(achou[id], foto)
			}
		}
		for _, e := range x {
			fotosNaResposta(e, chave, itens, achou)
		}
	}
}

// confereFotos exige que cada item esperado apareça na resposta, sempre com a foto esperada.
func confereFotos(t *testing.T, onde string, r resp, chave string, quer map[string]string) {
	t.Helper()
	if r.Status != 200 && r.Status != 201 {
		t.Errorf("%s: %d %.300s", onde, r.Status, r.Body)
		return
	}
	var v any
	if err := json.Unmarshal(r.Body, &v); err != nil {
		t.Errorf("%s: %v", onde, err)
		return
	}
	achou := map[string][]string{}
	fotosNaResposta(v, chave, quer, achou)
	for item, foto := range quer {
		if len(achou[item]) == 0 {
			t.Errorf("%s: o item %s não veio: %.600s", onde, item, r.Body)
		}
		for _, f := range achou[item] {
			if f != foto {
				t.Errorf("%s: item %s com foto %q, esperada %q", onde, item, f, foto)
			}
		}
	}
}

func TestLinhaDeProdutoLevaAFoto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Linha Foto")
	x := montarVendas(t, c)
	outra, _ := h.empresa("Linha Foto Outra")

	enviar := func(item string) string {
		r := c.upload("/v1/produtos/"+item+"/fotos", "foto.png", fotoPNG(t, 200, 150))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// arroz tem foto própria; o copo não tem; o Sabonete Limão (variação) usa a do pai
	arroz := enviar(x.arroz)
	var pai string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT pai_id FROM itens WHERE id = $1`, x.limao).Scan(&pai); err != nil {
		t.Fatal(err)
	}
	sabonete := enviar(pai)
	r := c.do("POST", "/v1/produtos", produto(x.b, "Vassoura acabando", map[string]any{
		"lojas": []map[string]any{{"loja_id": x.b.loja, "minimo": "20", "maximo": "30", "atual": "1"}}}))
	expect(t, r, 201)
	vassoura := r.M()["id"].(string)
	fotoVassoura := enviar(vassoura)

	quer := map[string]string{x.arroz: arroz, x.copo: "", x.limao: sabonete}
	linhas := []map[string]any{{"item_id": x.arroz, "quantidade": "2"}, {"item_id": x.copo, "quantidade": "2"}, {"item_id": x.limao, "quantidade": "2"}}
	// na venda, o arroz leva 10% de desconto: 2 × 15,60 = 31,20, total 28,08, preço unitário líquido 14,04
	comDesconto := []map[string]any{{"item_id": x.arroz, "quantidade": "2", "desconto": "10", "desconto_tipo": "percentual"}, linhas[1], linhas[2]}
	// cada resposta é conferida e, pelo mesmo caminho, pedida por outra empresa: a foto não pode sair dela
	ver := func(onde, path, chave string, quer map[string]string) {
		t.Helper()
		confereFotos(t, onde, c.do("GET", path, nil), chave, quer)
		o := outra.do("GET", path, nil)
		for _, f := range []string{arroz, sabonete, fotoVassoura} {
			if strings.Contains(string(o.Body), f) {
				t.Errorf("%s: outra empresa viu a foto: %.300s", onde, o.Body)
			}
		}
	}

	venda := vendaArroz(t, c, x, "2", map[string]any{"itens": comDesconto})
	vid := venda["id"].(string)
	ver("venda", "/v1/vendas/"+vid, "item_id", quer)
	ver("item para venda", "/v1/vendas/item/"+x.arroz, "id", map[string]string{x.arroz: arroz})
	ver("sugestões", "/v1/itens/sugestoes?q=Arroz", "id", map[string]string{x.arroz: arroz})
	ver("venda para devolução", fmt.Sprintf("/v1/devolucoes/venda?numero=%v", venda["numero_venda"]), "item_id", quer)
	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": vid, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	devolucao := "/v1/devolucoes/" + r.M()["id"].(string)
	ver("devolução", devolucao, "item_id", map[string]string{x.arroz: arroz})
	// a linha da prévia e a da devolução têm «Quantidade», «Preço» e «Total»: o preço unitário vem na resposta
	for onde, path := range map[string]string{"prévia rápida": "/v1/vendas/" + vid + "/previa", "devolução": devolucao} {
		r := c.do("GET", path, nil)
		expect(t, r, 200)
		for _, i := range r.M()["itens"].([]any) {
			linha := i.(map[string]any)
			u, _ := linha["valor_unit"].(string)
			if u == "" || u == "0.00" {
				t.Errorf("%s: linha sem o preço unitário: %.600s", onde, r.Body)
			}
			if nome, _ := linha["nome"].(string); strings.HasPrefix(nome, "Arroz") && u != "14.04" {
				t.Errorf("%s: preço unitário %q na linha com desconto, esperado o líquido 14.04: %.600s", onde, u, r.Body)
			}
		}
	}

	// revisões do orçamento
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": linhas})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}), 201)
	expect(t, c.do("PUT", "/v1/orcamentos/"+orc, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5"}}}), 200)
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}), 201)
	// só `linhas` é lista de produtos na tela; o retrato de cada revisão (`de`, `para`) não é desenhado
	comparar := "/v1/orcamentos/" + orc + "/revisoes/comparar?de=1&para=2"
	r = c.do("GET", comparar, nil)
	expect(t, r, 200)
	diferencas, err := json.Marshal(r.M()["linhas"])
	if err != nil {
		t.Fatal(err)
	}
	r.Body = diferencas
	confereFotos(t, "revisões", r, "item_id", quer)
	if o := outra.do("GET", comparar, nil); strings.Contains(string(o.Body), arroz) || strings.Contains(string(o.Body), sabonete) {
		t.Errorf("revisões: outra empresa viu a foto: %.300s", o.Body)
	}

	// compra, recebimento, a chegar e devolução ao fornecedor
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	comprar := func(situacao string) string {
		itens := []map[string]any{}
		for _, id := range []string{x.arroz, x.copo, x.limao} {
			itens = append(itens, map[string]any{"item_id": id, "quantidade": "10", "custo_unit": "5,00"})
		}
		r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "situacao_id": situacao, "itens": itens,
			"forma_pagamento": "parcelado", "parcelas": []map[string]any{{"vencimento": "2026-12-05", "valor": "75", "forma": "pix"}, {"vencimento": "2027-01-05", "valor": "75", "forma": "pix"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	aberta := comprar(sits[0]["id"].(string))
	ver("compra", "/v1/compras-produtos/"+aberta, "item_id", quer)
	ver("para receber", "/v1/compras-produtos/"+aberta+"/recebimento", "item_id", quer)
	ver("a chegar", "/v1/compras-produtos/a-chegar", "item_id", quer)
	confereFotos(t, "recebimento registrado", c.do("POST", "/v1/compras-produtos/"+aberta+"/recebimentos", map[string]any{"itens": []map[string]any{qtdRec(1, "4"), qtdRec(2, "4"), qtdRec(3, "4")}}), "item_id", quer)
	lancada := comprar(sits[2]["id"].(string))
	ver("para devolver ao fornecedor", "/v1/compras-produtos/"+lancada+"/devolucao", "item_id", quer)
	expect(t, c.do("POST", "/v1/compras-produtos/"+lancada+"/devolucoes", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	ver("devoluções ao fornecedor", "/v1/compras-produtos/"+lancada+"/devolucoes", "item_id", map[string]string{x.arroz: arroz})

	// cotação, ajuste e transferência
	r = c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05", "fornecedores": []map[string]any{{"fornecedor_id": forn, "email": "v@espumil.nitrous.test"}}, "itens": linhas})
	expect(t, r, 201)
	ver("cotação", "/v1/cotacoes/"+r.M()["id"].(string), "item_id", quer)
	r = c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": linhas})
	expect(t, r, 201)
	ver("ajuste", "/v1/ajustes-estoque/"+r.M()["id"].(string), "item_id", quer)
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Foto", "cnpj": "11444777000161"})
	expect(t, r, 201)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": r.M()["id"], "itens": linhas})
	expect(t, r, 201)
	ver("transferência", "/v1/transferencias/"+r.M()["id"].(string), "item_id", quer)

	// contagem: quem conta recebe a foto sem receber saldo
	r = c.do("POST", "/v1/contagens", map[string]any{"nome": "Corredor 1", "area": "Corredor 1"})
	expect(t, r, 201)
	cont := r.M()["id"].(string)
	ver("produtos para contar", "/v1/contagens/"+cont+"/produto?q=Arroz", "item_id", map[string]string{x.arroz: arroz})
	expect(t, c.do("POST", "/v1/contagens/"+cont+"/leituras", map[string]any{"item_id": x.arroz, "quantidade": "3", "chave": "foto-1"}), 201)
	ver("minhas leituras", "/v1/contagens/"+cont+"/minhas", "item_id", map[string]string{x.arroz: arroz})
	ver("contagem", "/v1/contagens/"+cont, "item_id", map[string]string{x.arroz: arroz})

	// reajuste, custo por loja e sugestão de compra
	confereFotos(t, "prévia do reajuste", c.do("POST", "/v1/reajustes-preco/previa", map[string]any{"filtro": map[string]any{}, "regra": regraReaj("percentual", "10", []string{"preco"}, "nenhum")}), "item_id", map[string]string{x.arroz: arroz, x.copo: ""})
	ver("custo do estoque", "/v1/custos-estoque?per_page=100", "item_id", map[string]string{x.arroz: arroz, x.copo: ""})
	ver("sugestão de compra", "/v1/estoque/reposicao", "item_id", map[string]string{vassoura: fotoVassoura})
	ver("itens para etiqueta", "/v1/etiquetas/itens?per_page=100", "id", map[string]string{x.arroz: arroz, x.copo: "", x.limao: sabonete})

	// a subconsulta da foto usa o índice de anexos, com o RLS da empresa (EXPLAIN como nitrous_app)
	ctx := context.Background()
	tx, err := h.db.App.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var empresa string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM itens WHERE id = $1`, x.arroz).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{`SELECT set_config('app.tenant_id', '` + empresa + `', true)`, `SET LOCAL enable_seqscan = off`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := tx.Query(ctx, `EXPLAIN (COSTS OFF) SELECT i.id, `+anexo.FotoItem("i.id", "i.pai_id")+` FROM itens i WHERE i.id = ANY(ARRAY['`+x.arroz+`','`+x.limao+`']::uuid[])`)
	if err != nil {
		t.Fatal(err)
	}
	plano, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("PLANO foto da linha\n%s", strings.Join(plano, "\n"))
	if !strings.Contains(strings.Join(plano, "\n"), "anexos_tenant_id_entidade_entidade_id_idx") {
		t.Error("a foto da linha não usa o índice de anexos")
	}
}

// Canais: pedido, lista de separação, anúncio e pergunta levam a foto do produto ligado; o pedido traz também o total da linha.
func TestLinhaDeProdutoLevaAFotoNosCanais(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Linha Foto", comFalsa(&sefazFalsa{}))
	outra, _ := x.h.empresa("Canais Linha Foto Outra")
	conta := x.contaPronta(t)
	cam := x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	r := x.c.upload("/v1/produtos/"+cam+"/fotos", "camiseta.png", fotoPNG(t, 200, 150))
	expect(t, r, 201)
	foto := r.M()["id"].(string)
	x.mundo.AdicionarPedido(pedidoML("2000001", "pago", "MLB1", "CAM-01", 2, "60", "15", cpfComprador))
	x.importarPedidos(t, conta)

	p := x.pedido(t, "2000001")
	linha := p["itens"].([]any)[0].(map[string]any)
	if linha["foto_id"] != foto || linha["total"] != "120.00" {
		t.Fatalf("linha do pedido do canal: %v", linha)
	}
	quer := map[string]string{cam: foto}
	confereFotos(t, "pedidos do canal", x.c.do("GET", "/v1/canais/pedidos?per_page=50", nil), "item_id", quer)
	confereFotos(t, "separação", x.c.do("POST", "/v1/canais/pedidos/separacao", map[string]any{"pedido_ids": []any{p["id"]}}), "item_id", quer)
	confereFotos(t, "anúncios", x.c.do("GET", "/v1/canais/anuncios?per_page=50", nil), "item_id", quer)

	x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: "Tem no tamanho G?", CompradorExtID: "5550001"})
	q := x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: "Entrega em quantos dias?", CompradorExtID: "5550002"})
	corpo, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "foto-1")
	if st := x.aviso(t, corpo); st != 200 {
		t.Fatalf("aviso: %d", st)
	}
	rodadasCanais(t, x.h, 4)
	r = x.c.do("GET", "/v1/canais/perguntas", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"foto_id":"`+foto+`"`) {
		t.Errorf("a pergunta não trouxe a foto do produto: %.400s", r.Body)
	}

	// quem só vê perguntas enxerga a miniatura de lista do produto perguntado, e só dele
	calca := x.produto(t, conta, "Calça", "CAL-01", "10", "60", "MLB2")
	r = x.c.upload("/v1/produtos/"+calca+"/fotos", "calca.png", fotoPNG(t, 200, 150))
	expect(t, r, 201)
	semPergunta := r.M()["id"].(string)
	atende := usuarioCom(t, x.h, x.c, "Paula Perguntas", "paula.perguntas@nitrous.test", []string{"canais.perguntas.ver"})
	largura := func(c *client, id string) int {
		t.Helper()
		r := c.do("GET", "/v1/campo/foto/"+id+"?w=640", nil)
		expect(t, r, 200)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(r.Body))
		if err != nil {
			t.Fatalf("miniatura: %v", err)
		}
		return cfg.Width
	}
	if w := largura(atende, foto); w > 160 {
		t.Errorf("quem só vê perguntas recebeu %d px, o teto é 160", w)
	}
	if w := largura(x.c, foto); w != 200 {
		t.Errorf("o dono segue recebendo a foto no tamanho pedido (até o original): %d px", w)
	}
	expect(t, atende.do("GET", "/v1/campo/foto/"+semPergunta, nil), 404)
	expect(t, x.c.do("GET", "/v1/campo/foto/"+semPergunta, nil), 200)
	alheio := usuarioCom(t, x.h, x.c, "Nuno Clientes", "nuno.clientes@nitrous.test", []string{"cadastros.clientes.ver"})
	expect(t, alheio.do("GET", "/v1/campo/foto/"+foto, nil), 403)
	expect(t, outra.do("GET", "/v1/campo/foto/"+foto, nil), 404)
	// quem só vê perguntas e trabalha em outra loja não recebe a foto do produto perguntado na loja principal
	r = x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Perguntas", "cnpj": "11444777000161"})
	expect(t, r, 201)
	g := x.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Perguntas da filial", "permissoes": []string{"canais.perguntas.ver"}})
	expect(t, g, 201)
	expect(t, x.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Fábio Filial", "email": "fabio.filial@nitrous.test", "lojas": []any{r.M()["id"]},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "perguntas-63-123"}}), 201)
	login := x.h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "fabio.filial@nitrous.test", "senha": "perguntas-63-123"})
	expect(t, login, 200)
	daFilial := &client{h: x.h, token: login.M()["access_token"].(string)}
	expect(t, daFilial.do("GET", "/v1/campo/foto/"+foto, nil), 404)

	for _, path := range []string{"/v1/canais/pedidos/" + p["id"].(string), "/v1/canais/pedidos", "/v1/canais/anuncios", "/v1/canais/perguntas"} {
		if o := outra.do("GET", path, nil); strings.Contains(string(o.Body), foto) {
			t.Errorf("%s: outra empresa viu a foto", path)
		}
	}
}
