package ml_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/ml/mlfake"
)

// CV-08: o conector do Mercado Livre publica anúncio e traduz as recusas do canal.

func credencial(t *testing.T, c conector.Conector, m *mlfake.Mundo) conector.Credencial {
	t.Helper()
	cr, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "http://x/retorno")
	if err != nil {
		t.Fatal(err)
	}
	return cr
}

func TestPublicadorDoMercadoLivre(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cr := credencial(t, c, m)
	ctx := context.Background()
	var pub conector.Publicador = c
	if !c.Recursos().Publicar || c.Recursos().TituloMax != 60 {
		t.Fatalf("recursos: %+v", c.Recursos())
	}

	sug, err := pub.PreverCategorias(ctx, cr, "caneca branca")
	if err != nil || len(sug) != 2 || sug[0].ID != "MLB1403" || strings.Join(sug[0].Caminho, ">") != "Casa, Móveis e Decoração>Cozinha>Canecas" {
		t.Fatalf("sugestão: %+v %v", sug, err)
	}
	if s, err := pub.PreverCategorias(ctx, cr, "  "); err != nil || s != nil {
		t.Fatalf("título vazio não consulta: %v %v", s, err)
	}
	if cat, err := pub.Categoria(ctx, cr, "MLB1430"); err != nil || cat.Folha {
		t.Fatalf("categoria com filhas não é folha: %+v %v", cat, err)
	}
	cat, err := pub.Categoria(ctx, cr, "MLB23332")
	if err != nil || !cat.Folha || cat.Nome != "Tênis" {
		t.Fatalf("folha: %+v %v", cat, err)
	}
	var regra *conector.ErrRegra
	if _, err := pub.Categoria(ctx, cr, "MLB000"); !errors.As(err, &regra) || !strings.Contains(regra.Msg, "não reconhece") {
		t.Fatalf("categoria desconhecida: %v", err)
	}

	atrs, err := pub.AtributosCategoria(ctx, cr, "MLB23332")
	if err != nil || len(atrs) != 5 {
		t.Fatalf("atributos: %+v %v", atrs, err)
	}
	if atrs[0].ID != "BRAND" || !atrs[0].Obrigatorio || atrs[1].ID != "GENDER" || atrs[1].Tipo != conector.AtribLista || len(atrs[1].Opcoes) != 3 {
		t.Fatalf("obrigatórios primeiro, lista com opções: %+v", atrs[:2])
	}
	for _, a := range atrs {
		if a.ID == "SELLER_SKU" || a.ID == "ITEM_CONDITION" {
			t.Fatalf("atributo que o Nitrous não mostra: %+v", a)
		}
		if a.ID == "PACKAGE_WEIGHT" && (a.Tipo != conector.AtribNumeroUnidade || len(a.Unidades) != 2) {
			t.Fatalf("número com unidade: %+v", a)
		}
	}

	op, err := pub.OpcoesVenda(ctx, cr, "MLB23332", decimal.RequireFromString("100"))
	if err != nil || len(op.Tipos) != 2 || op.Tipos[0].ID != "gold_special" || op.Tipos[0].Nome != "Clássico" || !op.Tipos[0].Tarifa.Equal(decimal.RequireFromString("11.50")) {
		t.Fatalf("tarifas (o tipo gratuito fica de fora): %+v %v", op, err)
	}
	if len(op.Envios) != 3 || len(op.Condicoes) != 2 {
		t.Fatalf("envios e condições da categoria: %+v", op)
	}
	if op, _ := pub.OpcoesVenda(ctx, cr, "MLB1403", decimal.Zero); len(op.Tipos) != 0 || len(op.Envios) != 2 {
		t.Fatalf("sem preço, sem tarifa; a caneca só aceita 2 modos: %+v", op)
	}

	foto, err := pub.EnviarFoto(ctx, cr, conector.FotoEnvio{Nome: "a.png", Tipo: "image/png", Bytes: []byte("\x89PNG....")})
	if err != nil || foto.ID == "" || !strings.HasPrefix(foto.URL, "https://") {
		t.Fatalf("foto: %+v %v", foto, err)
	}
	var val *conector.ErrValidacao
	if _, err := pub.EnviarFoto(ctx, cr, conector.FotoEnvio{Nome: "recusada.png", Bytes: []byte("x")}); !errors.As(err, &val) || val.Campos[0].Campo != "fotos" {
		t.Fatalf("foto recusada: %v", err)
	}

	novoAnuncio := conector.NovoAnuncio{Titulo: "Tênis Pro", Descricao: "d", CategoriaID: "MLB23332", Condicao: "new", TipoAnuncio: "gold_special", Preco: decimal.RequireFromString("99.9"), Qtd: 3, SKU: "TEN-1",
		Fotos: []string{foto.ID}, Frete: conector.Frete{Modo: "me2", FreteGratis: true},
		Atributos: []conector.ValorAtributo{{ID: "BRAND", Valor: "Marca"}, {ID: "GENDER", ValorID: "339665"}, {ID: "PACKAGE_WEIGHT", Valor: "400", Unidade: "g"}}}
	a, err := pub.Publicar(ctx, cr, novoAnuncio)
	if err != nil || !strings.HasPrefix(a.ExtID, "MLB") || a.Titulo != "Tênis Pro" || a.SKU != "TEN-1" || a.Qtd != 3 || !a.Preco.Equal(decimal.RequireFromString("99.90")) || a.Estado != "ativo" {
		t.Fatalf("publicar: %+v %v", a, err)
	}
	posts := m.Publicados()
	if len(posts) != 1 {
		t.Fatalf("posts: %v", posts)
	}
	p := posts[0]
	attrs := p["attributes"].([]any)
	if p["currency_id"] != "BRL" || p["buying_mode"] != "buy_it_now" || p["price"].(float64) != 99.9 || p["shipping"].(map[string]any)["free_shipping"] != true || len(attrs) != 4 ||
		attrs[2].(map[string]any)["value_name"] != "400 g" || attrs[1].(map[string]any)["value_id"] != "339665" || attrs[3].(map[string]any)["id"] != "SELLER_SKU" {
		t.Fatalf("corpo do POST: %v", p)
	}

	// o anúncio criado é achado pelo SKU (reconciliação)
	achados, err := pub.BuscarPorSKU(ctx, cr, "TEN-1")
	if err != nil || len(achados) != 1 || achados[0].ExtID != a.ExtID {
		t.Fatalf("busca por SKU: %+v %v", achados, err)
	}
	if achados, _ := pub.BuscarPorSKU(ctx, cr, "OUTRO"); len(achados) != 0 {
		t.Fatalf("outro SKU: %+v", achados)
	}
}

func TestPublicadorTraduzAsRecusasDoCanal(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cr := credencial(t, c, m)
	ctx := context.Background()
	foto, _ := c.EnviarFoto(ctx, cr, conector.FotoEnvio{Nome: "a.png", Bytes: []byte("x")})
	ruim := conector.NovoAnuncio{Titulo: strings.Repeat("t", 61), CategoriaID: "MLB1430", Condicao: "perfeito", TipoAnuncio: "free", Preco: decimal.Zero, Qtd: 0}
	_, err := c.Publicar(ctx, cr, ruim)
	var val *conector.ErrValidacao
	if !errors.As(err, &val) {
		t.Fatalf("recusa de validação: %v", err)
	}
	campos := map[string]string{}
	for _, f := range val.Campos {
		campos[f.Campo] = f.Msg
	}
	for _, k := range []string{"titulo", "categoria", "preco", "quantidade", "tipo_anuncio", "condicao", "fotos"} {
		if campos[k] == "" {
			t.Errorf("faltou o campo %s: %v", k, campos)
		}
	}
	if strings.Contains(strings.Join(mapaValores(campos), " "), "Validation error") {
		t.Fatalf("a mensagem do canal vai em português: %v", campos)
	}

	// atributos que faltam viram um erro por atributo
	ok := conector.NovoAnuncio{Titulo: "Tênis", CategoriaID: "MLB23332", Condicao: "new", TipoAnuncio: "gold_pro", Preco: decimal.NewFromInt(10), Qtd: 1, Fotos: []string{foto.ID}, Frete: conector.Frete{Modo: "me2"}}
	_, err = c.Publicar(ctx, cr, ok)
	if !errors.As(err, &val) || len(val.Campos) != 2 || val.Campos[0].Campo != "atributos.BRAND" || val.Campos[1].Campo != "atributos.GENDER" {
		t.Fatalf("atributos obrigatórios: %v %+v", err, val)
	}
	// valor inválido de um atributo
	ok.Atributos = []conector.ValorAtributo{{ID: "BRAND", Valor: "invalido"}, {ID: "GENDER", ValorID: "999"}}
	_, err = c.Publicar(ctx, cr, ok)
	if !errors.As(err, &val) || len(val.Campos) != 2 || val.Campos[0].Campo != "atributos.BRAND" || val.Campos[1].Campo != "atributos.GENDER" {
		t.Fatalf("atributos inválidos: %v %+v", err, val)
	}
	if len(m.Publicados()) != 0 {
		t.Fatal("nada foi criado")
	}

	// falha do canal: erro temporário, e a resposta perdida cria o anúncio mesmo assim
	ok.Atributos = []conector.ValorAtributo{{ID: "BRAND", Valor: "M"}, {ID: "GENDER", ValorID: "339665"}}
	m.FalharProximosPosts(1)
	var ind *conector.ErrIndisponivel
	if _, err = c.Publicar(ctx, cr, ok); !errors.As(err, &ind) || len(m.Publicados()) != 0 {
		t.Fatalf("503: %v", err)
	}
	m.PerderRespostaDosProximosPosts(1)
	if _, err = c.Publicar(ctx, cr, ok); !errors.As(err, &ind) || len(m.Publicados()) != 1 {
		t.Fatalf("502 com anúncio criado: %v %d", err, len(m.Publicados()))
	}
	// sem permissão de uso do token
	m.RevogarTokens()
	var aut *conector.ErrAutenticacao
	if _, err = c.Publicar(ctx, cr, ok); !errors.As(err, &aut) {
		t.Fatalf("token revogado: %v", err)
	}
}

func mapaValores(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
