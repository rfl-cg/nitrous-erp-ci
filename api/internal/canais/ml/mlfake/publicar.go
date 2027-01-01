package mlfake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/falsos"
)

// CV-08: o que o Mercado Livre falso responde para publicar um anúncio: categorias, atributos, tarifas, fotos e a criação do
// anúncio com as mesmas recusas (400 + cause[]) da API real. Os códigos de erro seguem o formato do portal, a confirmar com uma
// conta de teste de verdade.

type atributoFalso struct {
	ID, Nome, Tipo string
	Obrigatorio    bool
	Valores        [][2]string // id, nome
	Unidades       []string
}

type categoriaFalsa struct {
	ID, Nome string
	Caminho  []string
	Folha    bool
	Filhas   []string
	Atribs   []atributoFalso
	Envios   []string
}

var categoriasFalsas = map[string]categoriaFalsa{
	"MLB1430": {ID: "MLB1430", Nome: "Calçados, Roupas e Bolsas", Caminho: []string{"Calçados, Roupas e Bolsas"}, Filhas: []string{"MLB23332"}},
	"MLB23332": {ID: "MLB23332", Nome: "Tênis", Caminho: []string{"Calçados, Roupas e Bolsas", "Calçados", "Tênis"}, Folha: true, Envios: []string{"me2", "custom", "not_specified"},
		Atribs: []atributoFalso{
			{ID: "BRAND", Nome: "Marca", Tipo: "string", Obrigatorio: true},
			{ID: "GENDER", Nome: "Gênero", Tipo: "list", Obrigatorio: true, Valores: [][2]string{{"339665", "Masculino"}, {"339666", "Feminino"}, {"110461", "Sem gênero"}}},
			{ID: "COLOR", Nome: "Cor", Tipo: "string"},
			{ID: "PACKAGE_WEIGHT", Nome: "Peso da embalagem", Tipo: "number_unit", Unidades: []string{"g", "kg"}},
			{ID: "GTIN", Nome: "Código universal de produto", Tipo: "string"},
		}},
	"MLB1403": {ID: "MLB1403", Nome: "Canecas", Caminho: []string{"Casa, Móveis e Decoração", "Cozinha", "Canecas"}, Folha: true, Envios: []string{"me2", "custom"},
		Atribs: []atributoFalso{{ID: "BRAND", Nome: "Marca", Tipo: "string", Obrigatorio: true}, {ID: "CAPACITY", Nome: "Capacidade", Tipo: "number_unit", Unidades: []string{"ml", "l"}}}},
}

type estadoPub struct {
	fotos        int
	posts        []map[string]any
	falharPost   int
	perderPost   int
	seqItem      int
	criadas      map[string]bool
	fotosValidas map[string]bool
}

func (s *Servidor) pub() *estadoPub {
	if s.publicacao == nil {
		s.publicacao = &estadoPub{criadas: map[string]bool{}, fotosValidas: map[string]bool{}, seqItem: 3000000000}
	}
	return s.publicacao
}

// FalharProximosPosts faz os próximos n POST /items responderem 503 SEM criar o anúncio.
func (s *Servidor) FalharProximosPosts(n int) { s.mu.Lock(); s.pub().falharPost = n; s.mu.Unlock() }

// PerderRespostaDosProximosPosts faz os próximos n POST /items criarem o anúncio e responderem 502: o canal criou, mas quem chamou
// não soube (o caso que gera anúncio duplicado se a nova tentativa não procurar antes).
func (s *Servidor) PerderRespostaDosProximosPosts(n int) {
	s.mu.Lock()
	s.pub().perderPost = n
	s.mu.Unlock()
}

// Publicados devolve os corpos dos POST /items que criaram anúncio, na ordem.
func (s *Servidor) Publicados() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.pub().posts...)
}

// FotosEnviadas é quantas fotos o canal recebeu.
func (s *Servidor) FotosEnviadas() int { s.mu.Lock(); defer s.mu.Unlock(); return s.pub().fotos }

func (s *Servidor) categoriaRota(w http.ResponseWriter, r *http.Request) {
	resto := strings.Trim(strings.TrimPrefix(r.URL.Path, "/categories/"), "/")
	partes := strings.Split(resto, "/")
	rota := "category"
	if len(partes) == 2 && partes[1] == "attributes" {
		rota = "category-attributes"
	}
	if !s.autoriza(w, r, rota) {
		return
	}
	cat, ok := categoriasFalsas[partes[0]]
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Category "+partes[0]+" not found")
		return
	}
	if rota == "category-attributes" {
		out := []any{}
		for _, a := range cat.Atribs {
			tags := map[string]any{}
			if a.Obrigatorio {
				tags["required"] = true
			}
			o := map[string]any{"id": a.ID, "name": a.Nome, "tags": tags, "value_type": a.Tipo, "value_max_length": 255}
			if len(a.Valores) > 0 {
				vs := []any{}
				for _, v := range a.Valores {
					vs = append(vs, map[string]any{"id": v[0], "name": v[1]})
				}
				o["values"] = vs
			}
			if len(a.Unidades) > 0 {
				us := []any{}
				for _, u := range a.Unidades {
					us = append(us, map[string]any{"id": u, "name": u})
				}
				o["allowed_units"] = us
			}
			out = append(out, o)
		}
		// atributos que o Nitrous não mostra: o conector precisa ignorá-los
		out = append(out, map[string]any{"id": "SELLER_SKU", "name": "SKU", "tags": map[string]any{}, "value_type": "string"},
			map[string]any{"id": "ITEM_CONDITION", "name": "Condição do item", "tags": map[string]any{"hidden": true, "required": true}, "value_type": "list"})
		falsos.JSON(w, http.StatusOK, out)
		return
	}
	path := []any{}
	for i, n := range cat.Caminho {
		id := cat.ID
		if i < len(cat.Caminho)-1 {
			id = fmt.Sprintf("MLB-PAI%d", i)
		}
		path = append(path, map[string]any{"id": id, "name": n})
	}
	filhas := []any{}
	for _, f := range cat.Filhas {
		filhas = append(filhas, map[string]any{"id": f, "name": categoriasFalsas[f].Nome})
	}
	settings := map[string]any{"item_conditions": []string{"new", "used", "not_specified"}}
	if len(cat.Envios) > 0 {
		settings["shipping_modes"] = cat.Envios
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"id": cat.ID, "name": cat.Nome, "path_from_root": path, "children_categories": filhas, "settings": settings})
}

func (s *Servidor) domainDiscovery(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "domain-discovery") {
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	ordem := []string{"MLB23332", "MLB1403"}
	if strings.Contains(q, "caneca") {
		ordem = []string{"MLB1403", "MLB23332"}
	}
	out := []any{}
	for _, id := range ordem {
		c := categoriasFalsas[id]
		out = append(out, map[string]any{"domain_id": "MLB-" + strings.ToUpper(c.Nome), "domain_name": c.Nome, "category_id": c.ID, "category_name": c.Nome, "attributes": []any{}})
	}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) listingPrices(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "listing-prices") {
		return
	}
	p, err := decimal.NewFromString(r.URL.Query().Get("price"))
	if err != nil || !p.IsPositive() || r.URL.Query().Get("category_id") == "" {
		erroML(w, http.StatusBadRequest, "bad_request", "price and category_id are required")
		return
	}
	fixa := decimal.Zero
	if p.LessThan(decimal.NewFromInt(79)) {
		fixa = decimal.RequireFromString("6.75")
	}
	tarifa := func(pct string) json.Number {
		return json.Number(p.Mul(decimal.RequireFromString(pct)).Div(decimal.NewFromInt(100)).Add(fixa).Round(2).String())
	}
	falsos.JSON(w, http.StatusOK, []any{
		map[string]any{"listing_type_id": "free", "listing_type_name": "Grátis", "sale_fee_amount": 0, "currency_id": "BRL"},
		map[string]any{"listing_type_id": "gold_special", "listing_type_name": "Clássico", "sale_fee_amount": tarifa("11.5"), "currency_id": "BRL"},
		map[string]any{"listing_type_id": "gold_pro", "listing_type_name": "Premium", "sale_fee_amount": tarifa("16.5"), "currency_id": "BRL"},
	})
}

func (s *Servidor) upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "picture-upload") {
		return
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		erroML(w, http.StatusBadRequest, "bad_request", "multipart body required")
		return
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		erroML(w, http.StatusBadRequest, "bad_request", "file field required")
		return
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	if len(b) == 0 || strings.Contains(h.Filename, "recusada") {
		erroML(w, http.StatusBadRequest, "invalid_picture", "The picture is not valid")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pub()
	p.fotos++
	id := fmt.Sprintf("FOTO-%04d", p.fotos)
	p.fotosValidas[id] = true
	falsos.JSON(w, http.StatusCreated, map[string]any{"id": id, "variations": []any{map[string]any{"size": "500x500", "url": "http://img.fake/" + id + ".jpg", "secure_url": "https://img.fake/" + id + ".jpg"}}})
}

func causa(code, msg string, refs ...string) map[string]any {
	return map[string]any{"type": "error", "code": code, "message": msg, "references": refs}
}

// criarItem cria o anúncio (POST /items) com a validação do canal.
func (s *Servidor) criarItem(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "post-item") {
		return
	}
	b, _ := io.ReadAll(r.Body)
	var in struct {
		Titulo string          `json:"title"`
		Cat    string          `json:"category_id"`
		Preco  decimal.Decimal `json:"price"`
		Qtd    int             `json:"available_quantity"`
		Cond   string          `json:"condition"`
		Tipo   string          `json:"listing_type_id"`
		SKU    string          `json:"seller_custom_field"`
		Fotos  []struct {
			ID string `json:"id"`
		} `json:"pictures"`
		Atribs []struct {
			ID      string `json:"id"`
			ValorID string `json:"value_id"`
			Valor   string `json:"value_name"`
		} `json:"attributes"`
		Envio struct {
			Modo string `json:"mode"`
		} `json:"shipping"`
	}
	if json.Unmarshal(b, &in) != nil {
		erroML(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pub()
	if p.falharPost > 0 {
		p.falharPost--
		erroML(w, http.StatusServiceUnavailable, "service_unavailable", "Service Unavailable")
		return
	}
	var causas []any
	if t := strings.TrimSpace(in.Titulo); t == "" || len([]rune(t)) > 60 {
		causas = append(causas, causa("item.title.invalid", "Title is empty or longer than 60 characters", "item.title"))
	}
	cat, ok := categoriasFalsas[in.Cat]
	switch {
	case !ok || !cat.Folha:
		causas = append(causas, causa("item.category_id.invalid", "Category "+in.Cat+" is not a leaf category", "item.category_id"))
	default:
		falta, invalidos := []string{}, []string{}
		for _, a := range cat.Atribs {
			var achou bool
			for _, x := range in.Atribs {
				if x.ID != a.ID {
					continue
				}
				if x.ValorID == "" && strings.TrimSpace(x.Valor) == "" {
					continue
				}
				achou = true
				if strings.EqualFold(strings.TrimSpace(x.Valor), "invalido") { // cenário: valor que o canal recusa
					invalidos = append(invalidos, a.ID)
				}
				if len(a.Valores) > 0 && x.ValorID != "" {
					bom := false
					for _, v := range a.Valores {
						bom = bom || v[0] == x.ValorID
					}
					if !bom {
						invalidos = append(invalidos, a.ID)
					}
				}
			}
			if a.Obrigatorio && !achou {
				falta = append(falta, a.ID)
			}
		}
		if len(falta) > 0 {
			sort.Strings(falta)
			causas = append(causas, causa("item.attributes.missing_required", "The attributes ["+strings.Join(falta, ",")+"] are required for category "+cat.ID+" and channel marketplace.", "item.attributes"))
		}
		for _, id := range invalidos {
			causas = append(causas, causa("item.attributes.invalid_values", "The attribute ["+id+"] has an invalid value.", "item.attributes"))
		}
		if m := in.Envio.Modo; m != "" && len(cat.Envios) > 0 {
			bom := false
			for _, e := range cat.Envios {
				bom = bom || e == m
			}
			if !bom {
				causas = append(causas, causa("shipping.mode.invalid", "Shipping mode "+m+" is not allowed for this category", "item.shipping.mode"))
			}
		}
	}
	if !in.Preco.IsPositive() {
		causas = append(causas, causa("item.price.invalid", "Price must be greater than zero", "item.price"))
	}
	if in.Qtd < 1 {
		causas = append(causas, causa("item.available_quantity.invalid", "Available quantity must be at least 1", "item.available_quantity"))
	}
	if in.Tipo != "gold_special" && in.Tipo != "gold_pro" {
		causas = append(causas, causa("item.listing_type_id.invalid", "Listing type "+in.Tipo+" is not valid", "item.listing_type_id"))
	}
	if in.Cond != "new" && in.Cond != "used" {
		causas = append(causas, causa("item.condition.invalid", "Condition is not valid", "item.condition"))
	}
	if len(in.Fotos) == 0 {
		causas = append(causas, causa("item.pictures.invalid", "At least one picture is required", "item.pictures"))
	}
	for _, f := range in.Fotos {
		if !p.fotosValidas[f.ID] {
			causas = append(causas, causa("item.pictures.invalid", "Picture "+f.ID+" does not exist", "item.pictures"))
			break
		}
	}
	if len(causas) > 0 {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"message": "Validation error", "error": "validation_error", "status": 400, "cause": causas})
		return
	}
	p.seqItem++
	id := fmt.Sprintf("MLB%d", p.seqItem)
	a := &conector.Anuncio{ExtID: id, Titulo: in.Titulo, Permalink: "https://produto.mercadolivre.com.br/" + id, SKU: in.SKU, Estado: "ativo", Preco: in.Preco, Qtd: in.Qtd}
	if strings.HasPrefix(in.SKU, conector.PrefixoMarcador) { // marca do Nitrous em seller_custom_field; o SKU real vai no atributo SELLER_SKU
		a.Marcador, a.SKU = in.SKU, ""
		for _, x := range in.Atribs {
			if x.ID == "SELLER_SKU" {
				a.SKU = x.Valor
			}
		}
	}
	s.anuncios[id] = a
	s.ordemAnun = append(s.ordemAnun, id)
	var corpo map[string]any
	_ = json.Unmarshal(b, &corpo)
	p.posts = append(p.posts, corpo)
	if p.perderPost > 0 {
		p.perderPost--
		erroML(w, http.StatusBadGateway, "bad_gateway", "Bad Gateway")
		return
	}
	falsos.JSON(w, http.StatusCreated, itemJSON(a))
}

// buscaPorSKU atende GET /users/{id}/items/search?seller_custom_field=…
func (s *Servidor) buscaPorSKU(w http.ResponseWriter, r *http.Request, vendedor string) {
	sku := r.URL.Query().Get("seller_custom_field")
	s.mu.Lock()
	defer s.mu.Unlock()
	if vendedor != s.vendedor {
		erroML(w, http.StatusBadRequest, "bad_request", "invalid search")
		return
	}
	ids := []string{}
	for _, id := range s.ordemAnun {
		if a := s.anuncios[id]; a != nil && (a.SKU == sku || a.Marcador == sku) {
			ids = append(ids, id)
		}
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"seller_id": vendedor, "results": ids, "paging": map[string]any{"limit": 50, "total": len(ids)}})
}
