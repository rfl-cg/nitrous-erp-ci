package rotas

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/rede"
)

// Servidores próprios de mapa (MAPA-02 e MAPA-03, docs/modulos/mapas-proprios.md): Valhalla (rotas) e Photon (endereços), no
// lugar do OSRM e do Nominatim públicos. Ligam por NITROUS_ROTEADOR=valhalla e NITROUS_GEOCODER=photon; o padrão não muda.

// maxValhalla é o máximo de pontos por consulta. O Valhalla traz 20 por padrão; scripts/mapas/preparar-valhalla.sh sobe o limite
// do servidor para 100, mas medido (Curitiba, 1 thread) 50 pontos levam ~7 s e 100 pontos ~34 s: acima de 50 vale o plano B.
const maxValhalla = 50

// clienteProprio é o cliente HTTP dos servidores próprios: platform/rede com PermitirLocal, porque ficam na rede interna do deploy
// (a política padrão, só endereço público, os recusaria). Metadados de nuvem e endereços não roteáveis continuam proibidos, e
// não segue redirecionamento. A URL vem do operador (NITROUS_VALHALLA_URL/NITROUS_PHOTON_URL), nunca do usuário.
func clienteProprio(limite time.Duration) *http.Client {
	return rede.Politica{PermitirLocal: true}.Cliente(limite)
}

// clienteJSON faz as chamadas HTTP dos dois provedores, com limite de tamanho e de tempo.
type clienteJSON struct {
	http   *http.Client
	agente string
}

func (c clienteJSON) fazer(ctx context.Context, metodo, u string, corpo any, v any) error {
	var leitor io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		leitor = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, u, leitor)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.agente)
	req.Header.Set("Accept", "application/json")
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := rede.LerResposta(res, 4<<20)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("serviço de mapas respondeu %d", res.StatusCode)
	}
	return json.Unmarshal(b, v)
}

// Valhalla é o roteador próprio. Implementa só Otimizar (o geocodificador vem de outro provedor); Rota e Matriz ficam prontas
// para as próximas telas.
type Valhalla struct {
	base string
	c    clienteJSON
}

func NovoValhalla(c ConfigMapas) *Valhalla {
	ag := c.UserAgent
	if ag == "" {
		ag = userAgentPadrao
	}
	return &Valhalla{base: strings.TrimRight(c.ValhallaURL, "/"), c: clienteJSON{http: clienteProprio(25 * time.Second), agente: ag}}
}

type vLocal struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

func vLocais(ps []Ponto) []vLocal {
	r := make([]vLocal, len(ps))
	for i, p := range ps {
		r[i] = vLocal{p.Lat, p.Lng}
	}
	return r
}

// Otimizar usa o /optimized_route. O Valhalla fixa o primeiro e o último ponto; como a visita não precisa voltar nem terminar num
// lugar combinado (o OSRM aqui usa destination=any), o último é o ponto mais longe do primeiro e os outros são reordenados.
// Diferença de qualidade: o OSRM escolhe livremente onde a viagem termina; aqui o fim é imposto (o mais longe em linha reta), então
// a ordem pode ser um pouco pior quando o melhor fim seria outro ponto (docs/modulos/mapas-proprios.md §1). Com 3 pontos a ordem é
// só [primeiro, meio, mais longe], mas o Valhalla devolve km e minutos reais pelas ruas.
func (v *Valhalla) Otimizar(ctx context.Context, pontos []Ponto) (Otimizada, error) {
	if len(pontos) < 3 { // mesmo atalho do OSM: com 0 a 2 pontos não há o que reordenar
		ordem := ordenadosPor(len(pontos), func(i int) int { return i })
		return Otimizada{Ordem: ordem, Km: distanciaDaOrdem(pontos, ordem), Minutos: 0, Provedor: "proximidade", Trechos: trechosDaOrdem(pontos, ordem)}, nil
	}
	if len(pontos) <= maxValhalla && v.base != "" {
		if r, err := v.otimizada(ctx, pontos); err == nil {
			return r, nil
		}
	}
	ordem, km, min := ordemPorProximidade(pontos)
	return Otimizada{Ordem: ordem, Km: km, Minutos: min, Provedor: "proximidade", Trechos: trechosDaOrdem(pontos, ordem)}, nil
}

func (v *Valhalla) otimizada(ctx context.Context, pontos []Ponto) (Otimizada, error) {
	fim := 1
	for i := 2; i < len(pontos); i++ {
		if DistanciaM(pontos[0], pontos[i]) > DistanciaM(pontos[0], pontos[fim]) {
			fim = i
		}
	}
	// entrada: 0, os demais na ordem dada e o mais longe por último; idx guarda o índice original de cada posição
	idx := []int{0}
	for i := 1; i < len(pontos); i++ {
		if i != fim {
			idx = append(idx, i)
		}
	}
	idx = append(idx, fim)
	ps := make([]Ponto, len(idx))
	for i, o := range idx {
		ps[i] = pontos[o]
	}
	var r struct {
		Trip struct {
			Status    int `json:"status"`
			Locations []struct {
				Original *int `json:"original_index"`
			} `json:"locations"`
			Summary struct {
				Length float64 `json:"length"` // km
				Time   float64 `json:"time"`   // segundos
			} `json:"summary"`
			// Legs vêm na ordem da rota otimizada: Legs[k] vai da parada k à k+1 (a mesma ordem de Ordem).
			Legs []struct {
				Summary struct {
					Length float64 `json:"length"` // km
					Time   float64 `json:"time"`   // segundos
				} `json:"summary"`
			} `json:"legs"`
		} `json:"trip"`
	}
	req := map[string]any{"locations": vLocais(ps), "costing": "auto", "units": "kilometers"}
	if err := v.c.fazer(ctx, http.MethodPost, v.base+"/optimized_route", req, &r); err != nil {
		return Otimizada{}, err
	}
	if r.Trip.Status != 0 || len(r.Trip.Locations) != len(ps) {
		return Otimizada{}, errors.New("Valhalla sem rota")
	}
	ordem := make([]int, len(ps))
	visto := make([]bool, len(ps))
	for i, l := range r.Trip.Locations {
		if l.Original == nil || *l.Original < 0 || *l.Original >= len(ps) || visto[*l.Original] {
			return Otimizada{}, errors.New("Valhalla devolveu pontos fora do pedido")
		}
		visto[*l.Original] = true
		ordem[i] = idx[*l.Original]
	}
	if ordem[0] != 0 {
		return Otimizada{}, errors.New("Valhalla não partiu do primeiro ponto")
	}
	res := Otimizada{Ordem: ordem, Km: float64(int(r.Trip.Summary.Length*10+0.5)) / 10, Minutos: int(r.Trip.Summary.Time/60 + 0.5), Provedor: "valhalla"}
	if len(r.Trip.Legs) == len(ps)-1 {
		for _, l := range r.Trip.Legs {
			res.Trechos = append(res.Trechos, Trecho{Km: l.Summary.Length, Minutos: l.Summary.Time / 60})
		}
	} else {
		res.Trechos = trechosDaOrdem(pontos, ordem)
	}
	return res, nil
}

// Rota calcula o trecho entre dois ou mais pontos na ordem dada (/route): km e minutos.
func (v *Valhalla) Rota(ctx context.Context, pontos []Ponto) (km float64, minutos int, err error) {
	if len(pontos) < 2 || len(pontos) > maxValhalla {
		return 0, 0, errors.New("a rota pede de 2 a 50 pontos")
	}
	var r struct {
		Trip struct {
			Status  int `json:"status"`
			Summary struct {
				Length float64 `json:"length"`
				Time   float64 `json:"time"`
			} `json:"summary"`
		} `json:"trip"`
	}
	req := map[string]any{"locations": vLocais(pontos), "costing": "auto", "units": "kilometers"}
	if err = v.c.fazer(ctx, http.MethodPost, v.base+"/route", req, &r); err != nil {
		return 0, 0, err
	}
	if r.Trip.Status != 0 {
		return 0, 0, errors.New("Valhalla sem rota")
	}
	return float64(int(r.Trip.Summary.Length*10+0.5)) / 10, int(r.Trip.Summary.Time/60 + 0.5), nil
}

// Matriz devolve, para cada par origem→destino, a distância em km e o tempo em minutos (/sources_to_targets). -1 = sem caminho.
func (v *Valhalla) Matriz(ctx context.Context, origens, destinos []Ponto) (km [][]float64, min [][]int, err error) {
	if len(origens) == 0 || len(destinos) == 0 || len(origens) > maxValhalla || len(destinos) > maxValhalla {
		return nil, nil, errors.New("a matriz pede de 1 a 50 pontos de cada lado")
	}
	var r struct {
		Matriz [][]struct {
			Distancia *float64 `json:"distance"`
			Tempo     *float64 `json:"time"`
		} `json:"sources_to_targets"`
	}
	req := map[string]any{"sources": vLocais(origens), "targets": vLocais(destinos), "costing": "auto", "units": "kilometers"}
	if err = v.c.fazer(ctx, http.MethodPost, v.base+"/sources_to_targets", req, &r); err != nil {
		return nil, nil, err
	}
	if len(r.Matriz) != len(origens) {
		return nil, nil, errors.New("matriz do Valhalla incompleta")
	}
	for i, linha := range r.Matriz {
		if len(linha) != len(destinos) {
			return nil, nil, errors.New("matriz do Valhalla incompleta")
		}
		km, min = append(km, make([]float64, len(linha))), append(min, make([]int, len(linha)))
		for j, c := range linha {
			if c.Distancia == nil || c.Tempo == nil {
				km[i][j], min[i][j] = -1, -1
				continue
			}
			km[i][j], min[i][j] = *c.Distancia, int(*c.Tempo/60+0.5)
		}
	}
	return km, min, nil
}

// Photon é o geocodificador próprio. Sem intervalo mínimo: o servidor é nosso.
type Photon struct {
	base string
	c    clienteJSON
}

func NovoPhoton(c ConfigMapas) *Photon {
	ag := c.UserAgent
	if ag == "" {
		ag = userAgentPadrao
	}
	return &Photon{base: strings.TrimRight(c.PhotonURL, "/"), c: clienteJSON{http: clienteProprio(8 * time.Second), agente: ag}}
}

// caixaBrasil limita a busca ao Brasil: minLon,minLat,maxLon,maxLat.
const caixaBrasil = "-74.1,-33.8,-34.7,5.4"

type photonResposta struct {
	Features []struct {
		Geometry struct {
			Coordinates []float64 `json:"coordinates"` // [lon, lat]
		} `json:"geometry"`
		Properties struct {
			CountryCode string `json:"countrycode"`
			Name        string `json:"name"`
			Street      string `json:"street"`
			HouseNumber string `json:"housenumber"`
			City        string `json:"city"`
			State       string `json:"state"`
			Postcode    string `json:"postcode"`
		} `json:"properties"`
	} `json:"features"`
}

func (r photonResposta) primeiro() (Ponto, bool, error) {
	for _, f := range r.Features {
		if cc := f.Properties.CountryCode; cc != "" && !strings.EqualFold(cc, "BR") {
			continue
		}
		if len(f.Geometry.Coordinates) < 2 {
			return Ponto{}, false, errors.New("resposta do Photon sem coordenadas")
		}
		p := Ponto{f.Geometry.Coordinates[1], f.Geometry.Coordinates[0]}
		if !p.valido() {
			return Ponto{}, false, errors.New("resposta do Photon com coordenadas inválidas")
		}
		return p, true, nil
	}
	return Ponto{}, false, nil
}

func (p *Photon) Geocodificar(ctx context.Context, endereco string) (Ponto, bool, error) {
	if strings.TrimSpace(endereco) == "" {
		return Ponto{}, false, nil
	}
	q := url.Values{"q": {endereco}, "limit": {"3"}, "bbox": {caixaBrasil}, "lang": {"default"}}
	if v, ok := viesDe(ctx); ok { // favorece resultados perto da loja (o Photon aceita lat/lon como ponto de preferência)
		q.Set("lat", strconv.FormatFloat(v.Lat, 'f', 6, 64))
		q.Set("lon", strconv.FormatFloat(v.Lng, 'f', 6, 64))
	}
	var r photonResposta
	if err := p.c.fazer(ctx, http.MethodGet, p.base+"/api?"+q.Encode(), nil, &r); err != nil {
		return Ponto{}, false, err
	}
	return r.primeiro()
}

type chaveVies struct{}

// ComVies marca no contexto o ponto (ex.: a loja) que o Photon usa como preferência de proximidade, sem mudar a assinatura de
// Mapas.Geocodificar. Ponto inválido (ou zerado) é ignorado. Os outros provedores ignoram o viés.
func ComVies(ctx context.Context, p Ponto) context.Context {
	if !p.valido() || p == (Ponto{}) {
		return ctx
	}
	return context.WithValue(ctx, chaveVies{}, p)
}

func viesDe(ctx context.Context) (Ponto, bool) {
	p, ok := ctx.Value(chaveVies{}).(Ponto)
	return p, ok
}

// Saude confere se o servidor responde (/status do Photon). Usado pelo /readyz só para informar, nunca para reprovar.
func (p *Photon) Saude(ctx context.Context) error {
	var r json.RawMessage
	return p.c.fazer(ctx, http.MethodGet, p.base+"/status", nil, &r)
}

// Reverso acha o endereço mais perto de um ponto, em uma linha.
func (p *Photon) Reverso(ctx context.Context, pt Ponto) (string, bool, error) {
	q := url.Values{"lat": {strconv.FormatFloat(pt.Lat, 'f', 6, 64)}, "lon": {strconv.FormatFloat(pt.Lng, 'f', 6, 64)}, "limit": {"1"}, "lang": {"default"}}
	var r photonResposta
	if err := p.c.fazer(ctx, http.MethodGet, p.base+"/reverse?"+q.Encode(), nil, &r); err != nil {
		return "", false, err
	}
	if len(r.Features) == 0 {
		return "", false, nil
	}
	pr := r.Features[0].Properties
	var partes []string
	rua := strings.TrimSpace(pr.Street + " " + pr.HouseNumber)
	for _, s := range []string{rua, nomeSeDiferente(pr.Name, pr.Street), pr.City, pr.State, pr.Postcode} {
		if s = strings.TrimSpace(s); s != "" && (len(partes) == 0 || partes[len(partes)-1] != s) {
			partes = append(partes, s)
		}
	}
	return strings.Join(partes, ", "), len(partes) > 0, nil
}

func nomeSeDiferente(nome, rua string) string {
	if strings.EqualFold(strings.TrimSpace(nome), strings.TrimSpace(rua)) {
		return ""
	}
	return nome
}
