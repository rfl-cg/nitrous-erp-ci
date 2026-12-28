package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
)

// FOTO-64: as telas que o lote 63 deixou sem foto. Cada resposta leva a foto principal do produto (sem foto, o campo não vem; a variação
// usa a do pai) e nada atravessa empresas.

func enviarFoto64(t *testing.T, c *client, item string) string {
	t.Helper()
	r := c.upload("/v1/produtos/"+item+"/fotos", "foto.png", fotoPNG(t, 200, 150))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func paiDe(t *testing.T, h *harness, item string) string {
	t.Helper()
	var pai string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT pai_id FROM itens WHERE id = $1`, item).Scan(&pai); err != nil {
		t.Fatal(err)
	}
	return pai
}

func semFotos64(t *testing.T, onde string, r resp, fotos ...string) {
	t.Helper()
	for _, f := range fotos {
		if strings.Contains(string(r.Body), f) {
			t.Errorf("%s: a resposta não devia trazer a foto %s: %.400s", onde, f, r.Body)
		}
	}
}

func TestFoto64GarantiaModelosContaRegrasEPainel(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Foto 64")
	x := montarVendas(t, c)
	outra, _ := h.empresa("Foto 64 Outra")
	arroz := enviarFoto64(t, c, x.arroz)
	sabonete := enviarFoto64(t, c, paiDe(t, h, x.limao))
	r := c.do("POST", "/v1/produtos", produto(x.b, "Vassoura acabando", map[string]any{
		"lojas": []map[string]any{{"loja_id": x.b.loja, "minimo": "20", "maximo": "30", "atual": "1"}}}))
	expect(t, r, 201)
	vassoura := enviarFoto64(t, c, r.M()["id"].(string))
	quer := map[string]string{x.arroz: arroz, x.copo: "", x.limao: sabonete}
	linhas := []map[string]any{{"item_id": x.arroz, "quantidade": "2"}, {"item_id": x.copo, "quantidade": "2"}, {"item_id": x.limao, "quantidade": "2"}}
	venda := vendaArroz(t, c, x, "2", map[string]any{"data": br.Hoje(), "itens": linhas})
	vid := venda["id"].(string)

	// garantia e conta da venda
	garantia := "/v1/garantias?numero=" + jsonNumero(t, venda["numero_venda"])
	confereFotos(t, "garantia", c.do("GET", garantia, nil), "item_id", quer)
	semFotos64(t, "garantia de outra empresa", outra.do("GET", garantia, nil), arroz, sabonete)
	confereFotos(t, "conta da venda", c.do("GET", "/v1/vendas/"+vid+"/conta", nil), "nome", map[string]string{"Arroz 5 kg": arroz, "Copo": ""})
	semFotos64(t, "conta da venda de outra empresa", outra.do("GET", "/v1/vendas/"+vid+"/conta", nil), arroz, sabonete)

	// modelos de pedido
	r = c.do("POST", "/v1/modelos-pedido", map[string]any{"etapa": "venda", "nome": "Reposição", "itens": linhas})
	expect(t, r, 201)
	confereFotos(t, "modelo criado", r, "item_id", quer)
	modelo := "/v1/modelos-pedido/" + r.M()["id"].(string)
	confereFotos(t, "modelo", c.do("GET", modelo, nil), "item_id", quer)
	confereFotos(t, "lista de modelos", c.do("GET", "/v1/modelos-pedido?etapa=venda", nil), "item_id", quer)
	semFotos64(t, "modelo de outra empresa", outra.do("GET", modelo, nil), arroz, sabonete)
	semFotos64(t, "modelos de outra empresa", outra.do("GET", "/v1/modelos-pedido?etapa=venda", nil), arroz, sabonete)

	// regra de preço por produto
	tabela := "/v1/tabelas-preco/" + x.b.tabela + "/regras"
	for _, item := range []string{x.arroz, x.copo} {
		expect(t, c.do("POST", tabela, map[string]any{"escopo": "item", "item_id": item, "qtd_minima": "10", "tipo_ajuste": "percentual", "valor": "-5", "ativo": true}), 201)
	}
	confereFotos(t, "regras de preço", c.do("GET", tabela, nil), "item_id", map[string]string{x.arroz: arroz, x.copo: ""})
	semFotos64(t, "regras de outra empresa", outra.do("GET", tabela, nil), arroz)

	// painel: produtos mais vendidos e estoque em alerta
	corpo := map[string]any{"de": br.Hoje(), "ate": br.Hoje(), "widgets": []any{widget("prod", "produtos_top"), widget("cli", "clientes_top"), widget("alerta", "estoque_alerta")}}
	r = c.do("POST", "/v1/painel/dados", corpo)
	confereFotos(t, "painel, produtos", r, "rotulo", map[string]string{"Arroz 5 kg": arroz, "Copo": "", "Comercial Serra Ltda": ""})
	confereFotos(t, "painel, estoque em alerta", r, "titulo", map[string]string{"Vassoura acabando": vassoura})
	semFotos64(t, "painel de outra empresa", outra.do("POST", "/v1/painel/dados", corpo), arroz, sabonete, vassoura)
}

func jsonNumero(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type relFoto64 struct {
	Blocos []struct {
		Colunas       []struct{ ID string }
		Linhas        [][]string
		ColunaProduto string `json:"coluna_produto"`
		Fotos         []string
	}
	Grupos []struct {
		Linhas [][]string
		Fotos  []string
	}
}

// Relatórios: a tela recebe `coluna_produto` e uma foto por linha; o arquivo exportado não muda.
func TestFoto64Relatorios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Foto 64 Relatorios")
	x := montarVendas(t, c)
	outra, _ := h.empresa("Foto 64 Relatorios Outra")
	arroz := enviarFoto64(t, c, x.arroz)
	sabonete := enviarFoto64(t, c, paiDe(t, h, x.limao))
	linhas := []map[string]any{{"item_id": x.arroz, "quantidade": "2"}, {"item_id": x.copo, "quantidade": "2"}, {"item_id": x.limao, "quantidade": "2"}}
	vendaArroz(t, c, x, "2", map[string]any{"data": br.Hoje(), "itens": linhas})

	var cat []struct{ ID string }
	c.do("GET", "/v1/relatorios", nil).JSON(&cat)
	comArroz := []string{}
	periodos := map[string]string{} // o período que cada relatório aceita: o de hoje ou nenhum
	for _, rel := range cat {
		periodo := "de=" + br.Hoje() + "&ate=" + br.Hoje()
		r := c.do("GET", "/v1/relatorios/"+rel.ID+"?"+periodo, nil)
		if r.Status == 422 {
			periodo = ""
			r = c.do("GET", "/v1/relatorios/"+rel.ID, nil)
		}
		if r.Status != 200 {
			continue // relatório que exige outro filtro
		}
		periodos[rel.ID] = periodo
		path := "/v1/relatorios/" + rel.ID + "?" + periodo
		var out relFoto64
		r.JSON(&out)
		for _, b := range out.Blocos {
			if b.ColunaProduto == "" {
				if len(b.Fotos) != 0 {
					t.Errorf("%s: fotos sem coluna de produto", rel.ID)
				}
				continue
			}
			col := slices.IndexFunc(b.Colunas, func(k struct{ ID string }) bool { return k.ID == b.ColunaProduto })
			if col < 0 {
				t.Errorf("%s: coluna_produto %q não está nas colunas", rel.ID, b.ColunaProduto)
				continue
			}
			conferir := func(ls [][]string, fotos []string) {
				if len(ls) != len(fotos) {
					t.Errorf("%s: %d linhas e %d fotos: %.500s", rel.ID, len(ls), len(fotos), r.Body)
					return
				}
				for i, l := range ls {
					nome, quer := l[col], ""
					switch {
					case strings.Contains(nome, "Arroz"):
						quer = arroz
						comArroz = append(comArroz, rel.ID)
					case strings.Contains(nome, "Sabonete"):
						quer = sabonete
					}
					if fotos[i] != quer {
						t.Errorf("%s: %q com foto %q, esperada %q", rel.ID, nome, fotos[i], quer)
					}
				}
			}
			if len(out.Grupos) == 0 {
				conferir(b.Linhas, b.Fotos)
			}
			for _, g := range out.Grupos {
				conferir(g.Linhas, g.Fotos)
			}
		}
		semFotos64(t, rel.ID+" de outra empresa", outra.do("GET", path, nil), arroz, sabonete)
	}
	for _, id := range []string{"produtos-vendidos", "itens-vendidos", "curva-abc-produtos", "estoque", "movimentacoes-estoque", "produtos"} {
		if !slices.Contains(comArroz, id) {
			t.Errorf("%s: o arroz não veio com a coluna do produto (vieram: %v)", id, comArroz)
		}
		csv := c.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&"+periodos[id], nil)
		expect(t, csv, 200)
		semFotos64(t, id+" exportado", csv, arroz, sabonete)
	}
	// sem a coluna do produto na tela, não há foto
	semFotos64(t, "sem a coluna do produto", c.do("GET", "/v1/relatorios/produtos-vendidos?colunas=quantidade&de="+br.Hoje()+"&ate="+br.Hoje(), nil), arroz, sabonete)
}

func TestFoto64Cliente360(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Foto 64 360")
	it := c.produtos(t, "Café com foto", "Açúcar sem foto", "Sal 360")
	foto := enviarFoto64(t, c.x.admin, it[0])
	cli := c.clientes[0]
	c.venda(t, h, cli, 900, 78, "100.00", it[0], it[1])
	c.venda(t, h, cli, 901, 64, "100.00", it[0], it[1])
	c.venda(t, h, cli, 902, 50, "100.00", it[2])
	r := c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/360", nil)
	confereFotos(t, "Cliente 360", r, "item_id", map[string]string{it[0]: foto, it[1]: ""})
	// quem vê a ficha vê a miniatura, pela mesma permissão
	expect(t, c.vend.do("GET", "/v1/campo/foto/"+foto, nil), 200)
}

func TestFoto64PrecosDeConcorrentes(t *testing.T) {
	ia := novaIAMonitor(t, encarteJSON)
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Foto 64 Monitor")
	outra, _ := h.empresa("Foto 64 Monitor Outra")
	b := carregarBase(t, c)
	detergente := itemConc(t, c, b, "Detergente líquido 500 ml", "2,49")
	desinfetante := itemConc(t, c, b, "Desinfetante 2 L", "8,90")
	foto := enviarFoto64(t, c, detergente)
	emp := empresaConc(t, c, "Atacadão Exemplo")
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "x", "valido_de": br.Hoje()})
	expect(t, r, 201)
	envio := "/v1/precos-concorrentes/envios/" + r.M()["id"].(string)
	r = c.do("POST", envio+"/ler", nil)
	expect(t, r, 200)
	quer := map[string]string{detergente: foto, desinfetante: ""}
	confereFotos(t, "envio lido", r, "item_id", quer)
	confereFotos(t, "envio aberto", c.do("GET", envio, nil), "item_id", quer)
	semFotos64(t, "envio de outra empresa", outra.do("GET", envio, nil), foto)
	linhas := r.M()["linhas"].([]any)
	expect(t, c.do("POST", envio+"/gravar", map[string]any{"linhas": []any{linhas[0], linhas[1]}}), 200)
	confereFotos(t, "comparação", c.do("GET", "/v1/precos-concorrentes/itens", nil), "item_id", quer)
	confereFotos(t, "ranking", c.do("GET", "/v1/precos-concorrentes/itens/"+detergente, nil), "item_id", map[string]string{detergente: foto})
	semFotos64(t, "comparação de outra empresa", outra.do("GET", "/v1/precos-concorrentes/itens", nil), foto)
}

func TestFoto64RastreioDeLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Foto 64 Lote")
	b := carregarBase(t, c)
	outra, _ := h.empresa("Foto 64 Lote Outra")
	com := produtoLote(t, c, b, "Iogurte com foto", "0", nil)
	sem := produtoLote(t, c, b, "Leite sem foto", "0", nil)
	foto := enviarFoto64(t, c, com)
	for item, quer := range map[string]string{com: foto, sem: ""} {
		expect(t, entradaLote(c, item, "7", "R1", diaEm(60)), 201)
		lote := "/v1/lotes-estoque/" + lotesDe(t, c, b.loja, item)["R1"]["id"].(string) + "/rastreio"
		confereFotos(t, "rastreio", c.do("GET", lote, nil), "item_id", map[string]string{item: quer})
		confereFotos(t, "rastreio por código", c.do("GET", "/v1/lotes-estoque/rastreio?item_id="+item+"&codigo=R1", nil), "item_id", map[string]string{item: quer})
		semFotos64(t, "rastreio de outra empresa", outra.do("GET", lote, nil), foto)
	}
}

// Variação em lote: a API ainda não liga o controle de lote em produto com variações, mas o rastreio lê a foto do pai quando a variação
// não tem a sua. O lote é gravado direto no banco.
func TestFoto64RastreioDeLoteDaVariacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Foto 64 Lote Variacao")
	b := carregarBase(t, c)
	outra, _ := h.empresa("Foto 64 Lote Variacao Outra")
	r := c.do("POST", "/v1/produtos", produto(b, "Chá em sabores", map[string]any{"possui_variacoes": true, "variacoes": []map[string]any{{"variacao": "Coco"}, {"variacao": "Limão"}}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	foto := enviarFoto64(t, c, pai)
	var variacao, lote string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM itens WHERE pai_id = $1 LIMIT 1`, pai).Scan(&variacao); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO item_lotes (id, tenant_id, item_id, codigo)
		SELECT gen_random_uuid(), tenant_id, id, 'RV1' FROM itens WHERE id = $1 RETURNING id`, variacao).Scan(&lote); err != nil {
		t.Fatal(err)
	}
	quer := map[string]string{variacao: foto}
	confereFotos(t, "rastreio da variação", c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil), "item_id", quer)
	confereFotos(t, "rastreio da variação por código", c.do("GET", "/v1/lotes-estoque/rastreio?item_id="+variacao+"&codigo=RV1", nil), "item_id", quer)
	semFotos64(t, "rastreio da variação em outra empresa", outra.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil), foto)
}

// A miniatura segue a permissão da tela que mostra o produto: cada perfil acrescentado pelo pacote recebe a foto; sem nenhuma, 403.
func TestFoto64PermissaoDaMiniatura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Foto 64 Permissao")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Item com miniatura", nil))
	expect(t, r, 201)
	caminho := "/v1/campo/foto/" + enviarFoto64(t, c, r.M()["id"].(string))
	for i, perm := range []string{"precos.concorrentes.ver", "vendas.auxiliares.ver", "itens.auxiliares.ver", "rotas.visitar", "rotas.ver", "rotas.editar"} {
		u := usuarioCom(t, h, c, "Perfil "+perm, fmt.Sprintf("foto64-%d@nitrous.test", i), []string{perm})
		if r := u.do("GET", caminho, nil); r.Status != 200 {
			t.Errorf("%s: esperava 200 na miniatura, veio %d: %.300s", perm, r.Status, r.Body)
		}
	}
	sem := usuarioCom(t, h, c, "Perfil sem produto", "foto64-sem@nitrous.test", []string{"agenda.ver"})
	expect(t, sem.do("GET", caminho, nil), 403)
}
