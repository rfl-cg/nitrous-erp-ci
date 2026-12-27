package ml

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/texto"
)

// CV-08: publicar anúncio no Mercado Livre (site MLB). O que o conector assume da API (docs/modulos/canais-venda.md §3, a confirmar no
// portal quando houver conta de teste):
//   - categoria sugerida: GET /sites/MLB/domain_discovery/search?q=<título>;
//   - categoria e se é folha: GET /categories/{id} (children_categories vazio = folha);
//   - atributos: GET /categories/{id}/attributes (tags.required, value_type, values, allowed_units);
//   - tarifa estimada: GET /sites/MLB/listing_prices?price=&category_id=;
//   - fotos: POST /pictures/items/upload (multipart, campo «file»); o anúncio usa {"id": <foto>};
//   - criar: POST /items; a recusa vem como 400 com cause[] (code, message, references[]).

var _ conector.Publicador = (*Conector)(nil)

// tiposAnuncioML são os tipos que o Nitrous oferece (os outros, gratuito e legados, ficam de fora).
var tiposAnuncioML = map[string]string{"gold_special": "Clássico", "gold_pro": "Premium"}

type categoriaML struct {
	ID       string                      `json:"id"`
	Nome     string                      `json:"name"`
	Caminho  []struct{ ID, Name string } `json:"path_from_root"`
	Filhas   []json.RawMessage           `json:"children_categories"`
	Settings struct {
		Envios    []string `json:"shipping_modes"`
		Condicoes []string `json:"item_conditions"`
	} `json:"settings"`
}

func (c categoriaML) paraNeutro() conector.CategoriaCanal {
	out := conector.CategoriaCanal{ID: c.ID, Nome: c.Nome, Folha: len(c.Filhas) == 0}
	for _, p := range c.Caminho {
		out.Caminho = append(out.Caminho, p.Name)
	}
	if len(out.Caminho) == 0 {
		out.Caminho = []string{c.Nome}
	}
	return out
}

func (c *Conector) categoriaML(ctx context.Context, cr conector.Credencial, id string) (categoriaML, error) {
	var cat categoriaML
	if strings.TrimSpace(id) == "" {
		return cat, &conector.ErrRegra{Codigo: "categoria", Msg: "Informe a categoria."}
	}
	err := c.get(ctx, cr, "/categories/"+url.PathEscape(id), &cat)
	if regra, ok := conector.Regra(err); ok && regra.Codigo == "nao_encontrado" {
		return cat, &conector.ErrRegra{Codigo: "categoria", Msg: "O Mercado Livre não reconhece esta categoria."}
	}
	return cat, err
}

func (c *Conector) Categoria(ctx context.Context, cr conector.Credencial, id string) (conector.CategoriaCanal, error) {
	cat, err := c.categoriaML(ctx, cr, id)
	if err != nil {
		return conector.CategoriaCanal{}, err
	}
	return cat.paraNeutro(), nil
}

func (c *Conector) PreverCategorias(ctx context.Context, cr conector.Credencial, titulo string) ([]conector.CategoriaSugerida, error) {
	titulo = strings.TrimSpace(titulo)
	if titulo == "" {
		return nil, nil
	}
	var res []struct {
		Dominio string `json:"domain_id"`
		Nome    string `json:"domain_name"`
		CatID   string `json:"category_id"`
		CatNome string `json:"category_name"`
	}
	if err := c.get(ctx, cr, "/sites/MLB/domain_discovery/search?"+url.Values{"limit": {"4"}, "q": {titulo}}.Encode(), &res); err != nil {
		return nil, err
	}
	var out []conector.CategoriaSugerida
	vistos := map[string]bool{}
	for _, r := range res {
		if r.CatID == "" || vistos[r.CatID] {
			continue
		}
		vistos[r.CatID] = true
		s := conector.CategoriaSugerida{ID: r.CatID, Nome: r.CatNome, Dominio: r.Dominio, Caminho: []string{r.CatNome}}
		if cat, err := c.categoriaML(ctx, cr, r.CatID); err == nil {
			s.Caminho, s.Nome = cat.paraNeutro().Caminho, cat.Nome
		}
		out = append(out, s)
	}
	return out, nil
}

type atributoCategoriaML struct {
	ID         string         `json:"id"`
	Nome       string         `json:"name"`
	Tags       map[string]any `json:"tags"`
	Tipo       string         `json:"value_type"`
	TamanhoMax int            `json:"value_max_length"`
	Dica       string         `json:"hint"`
	Valores    []struct {
		ID   idFlex `json:"id"`
		Nome string `json:"name"`
	} `json:"values"`
	Unidades []struct {
		ID   string `json:"id"`
		Nome string `json:"name"`
	} `json:"allowed_units"`
}

func (a atributoCategoriaML) tag(nome string) bool { v, _ := a.Tags[nome].(bool); return v }

func (c *Conector) AtributosCategoria(ctx context.Context, cr conector.Credencial, categoriaID string) ([]conector.AtributoCanal, error) {
	var res []atributoCategoriaML
	if err := c.get(ctx, cr, "/categories/"+url.PathEscape(categoriaID)+"/attributes", &res); err != nil {
		return nil, err
	}
	var out []conector.AtributoCanal
	for _, a := range res {
		// o SKU o Nitrous preenche; atributo escondido, só de leitura ou que o canal deduz não vai ao formulário
		if a.ID == "" || a.ID == "SELLER_SKU" || a.tag("hidden") || a.tag("read_only") || a.tag("inferred") || a.tag("fixed") {
			continue
		}
		n := conector.AtributoCanal{ID: a.ID, Nome: a.Nome, Obrigatorio: a.tag("required"), TamanhoMax: a.TamanhoMax, Dica: a.Dica}
		switch a.Tipo {
		case "number":
			n.Tipo = conector.AtribNumero
		case "number_unit":
			n.Tipo = conector.AtribNumeroUnidade
		case "boolean":
			n.Tipo = conector.AtribBooleano
		case "list":
			n.Tipo = conector.AtribLista
		default:
			n.Tipo = conector.AtribTexto
		}
		for _, v := range a.Valores {
			n.Opcoes = append(n.Opcoes, conector.OpcaoAtributo{ID: string(v.ID), Nome: v.Nome})
		}
		if n.Tipo == conector.AtribBooleano && len(n.Opcoes) > 0 {
			n.Tipo = conector.AtribLista // sim/não do canal vêm como opções
		}
		if n.Tipo == conector.AtribLista && len(n.Opcoes) == 0 {
			n.Tipo = conector.AtribTexto // lista sem opções cadastradas aceita texto livre
		}
		for _, u := range a.Unidades {
			n.Unidades = append(n.Unidades, u.ID)
		}
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Obrigatorio && !out[j].Obrigatorio })
	return out, nil
}

var nomeEnvio = map[string]string{"me2": "Mercado Envios", "custom": "Frete combinado pelo vendedor", "not_specified": "A combinar com o comprador"}
var nomeCondicao = map[string]string{"new": "Novo", "used": "Usado", "not_specified": "Não especificado"}

func (c *Conector) OpcoesVenda(ctx context.Context, cr conector.Credencial, categoriaID string, preco decimal.Decimal) (conector.OpcoesVenda, error) {
	cat, err := c.categoriaML(ctx, cr, categoriaID)
	if err != nil {
		return conector.OpcoesVenda{}, err
	}
	var out conector.OpcoesVenda
	for _, id := range orDefault(cat.Settings.Envios, []string{"me2", "custom"}) {
		if n, ok := nomeEnvio[id]; ok {
			out.Envios = append(out.Envios, conector.OpcaoEnvio{ID: id, Nome: n})
		}
	}
	for _, id := range orDefault(cat.Settings.Condicoes, []string{"new", "used"}) {
		if n, ok := nomeCondicao[id]; ok && id != "not_specified" {
			out.Condicoes = append(out.Condicoes, conector.OpcaoAtributo{ID: id, Nome: n})
		}
	}
	if !preco.IsPositive() {
		return out, nil
	}
	var tarifas []struct {
		Tipo   string          `json:"listing_type_id"`
		Tarifa decimal.Decimal `json:"sale_fee_amount"`
	}
	q := url.Values{"price": {preco.StringFixed(2)}, "category_id": {categoriaID}}
	if err := c.get(ctx, cr, "/sites/MLB/listing_prices?"+q.Encode(), &tarifas); err != nil {
		return out, err
	}
	for _, t := range tarifas {
		if nome, ok := tiposAnuncioML[t.Tipo]; ok {
			out.Tipos = append(out.Tipos, conector.TipoAnuncio{ID: t.Tipo, Nome: nome, Tarifa: t.Tarifa.Round(2)})
		}
	}
	sort.SliceStable(out.Tipos, func(i, j int) bool { return out.Tipos[i].ID == "gold_special" && out.Tipos[j].ID != "gold_special" }) // Clássico primeiro
	return out, nil
}

func orDefault(v, padrao []string) []string {
	if len(v) == 0 {
		return padrao
	}
	return v
}

func (c *Conector) EnviarFoto(ctx context.Context, cr conector.Credencial, f conector.FotoEnvio) (conector.FotoCanal, error) {
	var corpo bytes.Buffer
	mw := multipart.NewWriter(&corpo)
	cab := textproto.MIMEHeader{}
	cab.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(f.Nome)))
	tipo := f.Tipo
	if tipo == "" {
		tipo = http.DetectContentType(f.Bytes)
	}
	cab.Set("Content-Type", tipo)
	w, err := mw.CreatePart(cab)
	if err != nil {
		return conector.FotoCanal{}, err
	}
	if _, err := w.Write(f.Bytes); err != nil {
		return conector.FotoCanal{}, err
	}
	if err := mw.Close(); err != nil {
		return conector.FotoCanal{}, err
	}
	r, err := c.fazer(ctx, http.MethodPost, c.api+"/pictures/items/upload", cr.Acesso, mw.FormDataContentType(), corpo.Bytes())
	if err != nil {
		return conector.FotoCanal{}, err
	}
	if r.status == http.StatusBadRequest {
		return conector.FotoCanal{}, &conector.ErrValidacao{Campos: []conector.ErroCampo{{Campo: "fotos", Msg: "O Mercado Livre não aceitou a foto " + f.Nome + ". Use JPG ou PNG com pelo menos 500 px."}}}
	}
	if err := traduzir(r); err != nil {
		return conector.FotoCanal{}, err
	}
	var resp struct {
		ID        string `json:"id"`
		Variacoes []struct {
			URL string `json:"secure_url"`
		} `json:"variations"`
	}
	if err := json.Unmarshal(r.corpo, &resp); err != nil || resp.ID == "" {
		return conector.FotoCanal{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre ao enviar a foto."}
	}
	out := conector.FotoCanal{ID: resp.ID}
	if len(resp.Variacoes) > 0 {
		out.URL = resp.Variacoes[0].URL
	}
	return out, nil
}

func (c *Conector) Publicar(ctx context.Context, cr conector.Credencial, n conector.NovoAnuncio) (conector.Anuncio, error) {
	pics := []map[string]any{}
	for _, id := range n.Fotos {
		pics = append(pics, map[string]any{"id": id})
	}
	attrs := []map[string]any{}
	for _, a := range n.Atributos {
		m := map[string]any{"id": a.ID}
		switch {
		case a.ValorID != "":
			m["value_id"] = a.ValorID
		case a.Unidade != "":
			m["value_name"] = strings.TrimSpace(a.Valor + " " + a.Unidade)
		default:
			m["value_name"] = a.Valor
		}
		attrs = append(attrs, m)
	}
	if n.SKU != "" {
		attrs = append(attrs, map[string]any{"id": "SELLER_SKU", "value_name": n.SKU})
	}
	modo := n.Frete.Modo
	if modo == "" {
		modo = "not_specified"
	}
	campoVendedor := n.SKU
	if n.Marcador != "" { // a marca única fica em seller_custom_field (que a busca do canal acha); o SKU vai só no atributo SELLER_SKU
		campoVendedor = n.Marcador
	}
	corpo := map[string]any{
		"title": n.Titulo, "category_id": n.CategoriaID, "price": jsonNumero(n.Preco.Round(2).StringFixed(2)), "currency_id": "BRL",
		"available_quantity": n.Qtd, "buying_mode": "buy_it_now", "condition": n.Condicao, "listing_type_id": n.TipoAnuncio,
		"pictures": pics, "attributes": attrs, "seller_custom_field": campoVendedor,
		"shipping": map[string]any{"mode": modo, "local_pick_up": n.Frete.RetiradaLocal, "free_shipping": n.Frete.FreteGratis},
	}
	if strings.TrimSpace(n.Descricao) != "" {
		corpo["description"] = map[string]any{"plain_text": n.Descricao}
	}
	b, err := json.Marshal(corpo)
	if err != nil {
		return conector.Anuncio{}, err
	}
	r, err := c.fazer(ctx, http.MethodPost, c.api+"/items", cr.Acesso, "application/json", b)
	if err != nil {
		return conector.Anuncio{}, err
	}
	if r.status == http.StatusBadRequest || r.status == http.StatusUnprocessableEntity {
		return conector.Anuncio{}, validacaoML(r)
	}
	if err := traduzir(r); err != nil {
		return conector.Anuncio{}, err
	}
	var a anuncioML
	if err := json.Unmarshal(r.corpo, &a); err != nil || a.ID == "" {
		return conector.Anuncio{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre ao criar o anúncio."}
	}
	return a.paraNeutro(), nil
}

func (c *Conector) BuscarPorSKU(ctx context.Context, cr conector.Credencial, sku string) ([]conector.Anuncio, error) {
	if strings.TrimSpace(sku) == "" {
		return nil, nil
	}
	id, err := c.vendedor(ctx, cr)
	if err != nil {
		return nil, err
	}
	var busca struct {
		Resultados []string `json:"results"`
	}
	if err := c.get(ctx, cr, "/users/"+url.PathEscape(id)+"/items/search?"+url.Values{"seller_custom_field": {sku}}.Encode(), &busca); err != nil {
		return nil, err
	}
	if len(busca.Resultados) == 0 {
		return nil, nil
	}
	return c.ObterAnuncios(ctx, cr, busca.Resultados)
}

// ---------- erros de validação ----------

var (
	reColchetes = regexp.MustCompile(`\[([A-Za-z0-9_,\s]+)\]`)
	camposML    = []struct{ ref, campo, msg string }{
		{"title", "titulo", "O título não foi aceito pelo Mercado Livre."},
		{"category", "categoria", "A categoria não foi aceita pelo Mercado Livre."},
		{"price", "preco", "O preço não foi aceito pelo Mercado Livre."},
		{"available_quantity", "quantidade", "A quantidade não foi aceita pelo Mercado Livre."},
		{"pictures", "fotos", "As fotos não foram aceitas pelo Mercado Livre."},
		{"listing_type", "tipo_anuncio", "O tipo de anúncio não foi aceito pelo Mercado Livre."},
		{"condition", "condicao", "A condição do produto não foi aceita pelo Mercado Livre."},
		{"shipping", "frete", "O modo de envio não foi aceito pelo Mercado Livre."},
		{"description", "descricao", "A descrição não foi aceita pelo Mercado Livre."},
	}
)

// validacaoML traduz a recusa do POST /items para campos do formulário. A mensagem original do canal (cortada, sem token) vai
// junto para o vendedor entender o motivo.
func validacaoML(r resposta) error {
	e := lerErro(r.corpo)
	var cru struct {
		Causas []struct {
			Codigo      string   `json:"code"`
			Mensagem    string   `json:"message"`
			Referencias []string `json:"references"`
		} `json:"cause"`
	}
	_ = json.Unmarshal(r.corpo, &cru)
	v := &conector.ErrValidacao{}
	corta := func(s string) string {
		s = strings.TrimSpace(s)
		s = texto.LimitarBytes(s, 200)
		return s
	}
	for _, ca := range cru.Causas {
		ref := strings.Join(ca.Referencias, " ")
		low := strings.ToLower(ref + " " + ca.Codigo)
		switch {
		case strings.Contains(low, "attributes") || strings.Contains(low, "attribute"):
			ids := []string{}
			for _, m := range reColchetes.FindAllStringSubmatch(ca.Mensagem, -1) {
				for _, id := range strings.Split(m[1], ",") {
					if id = strings.ToUpper(strings.TrimSpace(id)); id != "" {
						ids = append(ids, id)
					}
				}
			}
			texto := "Atributo obrigatório ou inválido nesta categoria."
			if !strings.Contains(strings.ToLower(ca.Codigo), "missing") && len(ids) > 0 {
				texto = "Valor não aceito pelo Mercado Livre: " + corta(ca.Mensagem)
			}
			if len(ids) == 0 {
				v.Campos = append(v.Campos, conector.ErroCampo{Campo: "atributos", Codigo: ca.Codigo, Msg: "O Mercado Livre recusou os atributos: " + corta(ca.Mensagem)})
			}
			for _, id := range ids {
				v.Campos = append(v.Campos, conector.ErroCampo{Campo: "atributos." + id, Codigo: ca.Codigo, Msg: texto})
			}
			continue
		}
		campo, msg := "", "O Mercado Livre recusou: "+corta(ca.Mensagem)
		for _, k := range camposML {
			if strings.Contains(low, k.ref) {
				campo, msg = k.campo, k.msg+" "+corta(ca.Mensagem)
				break
			}
		}
		v.Campos = append(v.Campos, conector.ErroCampo{Campo: campo, Codigo: ca.Codigo, Msg: msg})
	}
	if len(v.Campos) == 0 {
		m := corta(e.Mensagem)
		if m == "" {
			m = "pedido recusado"
		}
		v.Campos = []conector.ErroCampo{{Msg: "O Mercado Livre recusou o anúncio: " + m}}
	}
	return v
}
