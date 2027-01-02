package rotas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/rede"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nitrous/api/internal/platform/espera"
)

// Mapas é o que o módulo pede aos serviços de mapa. Os públicos (Nominatim e OSRM do OpenStreetMap) são gratuitos e têm regras de
// uso: no máximo 1 consulta por segundo, cache do que já foi consultado e um User-Agent que identifique o aplicativo, sem dado
// pessoal. Os endereços são configuráveis (NITROUS_NOMINATIM_URL, NITROUS_OSRM_URL) para trocar por um servidor próprio depois.
type Mapas interface {
	// Geocodificar acha o ponto de um endereço. achou=false (sem erro) quando o serviço não conhece o endereço.
	Geocodificar(ctx context.Context, endereco string) (p Ponto, achou bool, err error)
	// Otimizar devolve os índices dos pontos na melhor ordem, partindo do primeiro, com a distância e a duração da rota.
	Otimizar(ctx context.Context, pontos []Ponto) (Otimizada, error)
}

// Otimizada é a ordem sugerida de uma rota.
type Otimizada struct {
	Ordem    []int
	Km       float64
	Minutos  int
	Provedor string // «osrm», «valhalla» ou «proximidade» (plano B)
	// Trechos são as pernas da rota, na ordem nova: Trechos[k] vai do ponto Ordem[k] ao Ordem[k+1] (len(Ordem)-1 itens; vazio quando não há).
	Trechos []Trecho
}

// Trecho é uma perna da rota.
type Trecho struct {
	Km      float64
	Minutos float64
}

// ConfigMapas são os endereços e o aplicativo que se apresenta aos serviços.
type ConfigMapas struct {
	NominatimURL string
	OSRMURL      string
	TilesURL     string
	UserAgent    string
	Falso        bool
	// MAPA-02/03: servidores próprios. Vazio = o padrão de sempre (OSRM e Nominatim).
	Roteador       string // «osrm» (padrão) ou «valhalla»
	Geocodificador string // «nominatim» (padrão) ou «photon»
	ValhallaURL    string
	PhotonURL      string
}

const (
	nominatimPadrao = "https://nominatim.openstreetmap.org"
	osrmPadrao      = "https://router.project-osrm.org"
	tilesPadrao     = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	userAgentPadrao = "NitrousERP/1.0 (ERP para comercio; geocodificacao com cache)"
	atribuicao      = "© colaboradores do OpenStreetMap"
)

// NovosMapas escolhe a implementação: a falsa (testes e E2E, sem rede) ou a do OpenStreetMap.
func NovosMapas(c ConfigMapas) (Mapas, string) {
	if c.TilesURL == "" {
		c.TilesURL = tilesPadrao
	}
	if c.Falso {
		return &Falso{}, c.TilesURL
	}
	r, g := strings.ToLower(strings.TrimSpace(c.Roteador)), strings.ToLower(strings.TrimSpace(c.Geocodificador))
	if (r == "" || r == "osrm") && (g == "" || g == "nominatim") {
		return NovoOSM(c), c.TilesURL
	}
	osm := NovoOSM(c)
	comb := &Combinado{Geo: osm, Rota: osm}
	// URL vazia com o provedor escolhido é erro de configuração (a produção recusa subir, config.Validate): fora dela, volta ao
	// padrão público com um erro no log em vez de chamar um endereço vazio.
	// Os dois avisos abaixo saem na subida do servidor, sem requisição: ficam no teto de scripts/check-registro.teto.json.
	if r == "valhalla" {
		if strings.TrimSpace(c.ValhallaURL) == "" {
			slog.Error("NITROUS_ROTEADOR=valhalla sem NITROUS_VALHALLA_URL: usando o OSRM")
		} else {
			comb.Rota = NovoValhalla(c)
		}
	}
	if g == "photon" {
		if strings.TrimSpace(c.PhotonURL) == "" {
			slog.Error("NITROUS_GEOCODER=photon sem NITROUS_PHOTON_URL: usando o Nominatim")
		} else {
			comb.Geo = NovoPhoton(c)
			comb.Reserva = osm // Photon fora do ar: o Nominatim responde no lugar
		}
	}
	return comb, c.TilesURL
}

// Combinado junta um geocodificador e um roteador de provedores diferentes (ex.: Photon + Valhalla).
type Combinado struct {
	Geo interface {
		Geocodificar(ctx context.Context, endereco string) (Ponto, bool, error)
	}
	Rota interface {
		Otimizar(ctx context.Context, pontos []Ponto) (Otimizada, error)
	}
	// Reserva responde quando Geo falha com erro («não achou» não conta). Nil = sem plano B.
	Reserva interface {
		Geocodificar(ctx context.Context, endereco string) (Ponto, bool, error)
	}
	fallbacks atomic.Int64
}

// Fallbacks conta quantas geocodificações caíram no plano B (para o log e os indicadores).
func (c *Combinado) Fallbacks() int64 { return c.fallbacks.Load() }

func (c *Combinado) Geocodificar(ctx context.Context, e string) (Ponto, bool, error) {
	p, achou, err := c.Geo.Geocodificar(ctx, e)
	if err == nil || c.Reserva == nil || ctx.Err() != nil {
		return p, achou, err
	}
	n := c.fallbacks.Add(1)
	slog.WarnContext(ctx, "geocodificador próprio falhou: usando o Nominatim", "erro", err, "fallbacks", n)
	return c.Reserva.Geocodificar(ctx, e)
}

// Saude devolve o estado do geocodificador próprio, se ele sabe se medir (Photon). ok=false: não há o que conferir.
func (c *Combinado) Saude(ctx context.Context) (ok bool, err error) {
	if s, is := c.Geo.(interface{ Saude(context.Context) error }); is {
		return true, s.Saude(ctx)
	}
	return false, nil
}
func (c *Combinado) Otimizar(ctx context.Context, p []Ponto) (Otimizada, error) {
	return c.Rota.Otimizar(ctx, p)
}

// OSM fala com o Nominatim (geocodificação) e o OSRM (melhor ordem de visita).
type OSM struct {
	nominatim, osrm, agente string
	http                    *http.Client
	intervalo               time.Duration

	mu      sync.Mutex
	proxima time.Time
}

func NovoOSM(c ConfigMapas) *OSM {
	// redirect-ok: Nominatim, OSRM e o Photon são públicos ou do próprio operador e sem credencial; podem responder 3xx no uso normal
	o := &OSM{nominatim: strings.TrimRight(c.NominatimURL, "/"), osrm: strings.TrimRight(c.OSRMURL, "/"), agente: c.UserAgent, http: &http.Client{Timeout: 12 * time.Second}, intervalo: 1100 * time.Millisecond}
	if o.nominatim == "" {
		o.nominatim = nominatimPadrao
	}
	if o.osrm == "" {
		o.osrm = osrmPadrao
	}
	if o.agente == "" {
		o.agente = userAgentPadrao
	}
	return o
}

// esperarVez garante o intervalo mínimo entre duas consultas ao Nominatim (a política de uso pede no máximo 1 por segundo).
func (o *OSM) esperarVez(ctx context.Context) error {
	o.mu.Lock()
	agora := time.Now()
	quando := o.proxima
	if quando.Before(agora) {
		quando = agora
	}
	o.proxima = quando.Add(o.intervalo)
	o.mu.Unlock()
	if d := time.Until(quando); d > 0 {
		return espera.Dormir(ctx, d)
	}
	return nil
}

func (o *OSM) pegar(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", o.agente)
	req.Header.Set("Accept", "application/json")
	res, err := o.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	corpo, err := rede.LerResposta(res, 2<<20)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("serviço de mapas respondeu %d", res.StatusCode)
	}
	return json.Unmarshal(corpo, v)
}

func (o *OSM) Geocodificar(ctx context.Context, endereco string) (Ponto, bool, error) {
	if strings.TrimSpace(endereco) == "" {
		return Ponto{}, false, nil
	}
	if err := o.esperarVez(ctx); err != nil {
		return Ponto{}, false, err
	}
	q := url.Values{"q": {endereco}, "format": {"jsonv2"}, "limit": {"1"}, "countrycodes": {"br"}}
	var r []struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	}
	if err := o.pegar(ctx, o.nominatim+"/search?"+q.Encode(), &r); err != nil {
		return Ponto{}, false, err
	}
	if len(r) == 0 {
		return Ponto{}, false, nil
	}
	lat, e1 := strconv.ParseFloat(r[0].Lat, 64)
	lng, e2 := strconv.ParseFloat(r[0].Lon, 64)
	if e1 != nil || e2 != nil {
		return Ponto{}, false, errors.New("resposta do Nominatim sem coordenadas")
	}
	return Ponto{lat, lng}, true, nil
}

// maxOSRM é o limite de pontos que o serviço público do OSRM aceita numa consulta de «trip».
const maxOSRM = 100

func (o *OSM) Otimizar(ctx context.Context, pontos []Ponto) (Otimizada, error) {
	if len(pontos) < 3 {
		ordem := ordenadosPor(len(pontos), func(i int) int { return i })
		return Otimizada{Ordem: ordem, Km: distanciaDaOrdem(pontos, ordem), Minutos: 0, Provedor: "proximidade", Trechos: trechosDaOrdem(pontos, ordem)}, nil
	}
	if len(pontos) <= maxOSRM {
		if r, err := o.trip(ctx, pontos); err == nil {
			return r, nil
		}
	}
	ordem, km, min := ordemPorProximidade(pontos)
	return Otimizada{Ordem: ordem, Km: km, Minutos: min, Provedor: "proximidade", Trechos: trechosDaOrdem(pontos, ordem)}, nil
}

func (o *OSM) trip(ctx context.Context, pontos []Ponto) (Otimizada, error) {
	partes := make([]string, len(pontos))
	for i, p := range pontos {
		partes[i] = strconv.FormatFloat(p.Lng, 'f', 6, 64) + "," + strconv.FormatFloat(p.Lat, 'f', 6, 64)
	}
	u := o.osrm + "/trip/v1/driving/" + strings.Join(partes, ";") + "?source=first&destination=any&roundtrip=false&overview=false"
	var r struct {
		Code      string `json:"code"`
		Waypoints []struct {
			Indice int `json:"waypoint_index"`
		} `json:"waypoints"`
		Trips []struct {
			Distancia float64 `json:"distance"`
			Duracao   float64 `json:"duration"`
			Legs      []struct {
				Distancia float64 `json:"distance"`
				Duracao   float64 `json:"duration"`
			} `json:"legs"`
		} `json:"trips"`
	}
	if err := o.pegar(ctx, u, &r); err != nil {
		return Otimizada{}, err
	}
	if r.Code != "Ok" || len(r.Waypoints) != len(pontos) || len(r.Trips) == 0 {
		return Otimizada{}, errors.New("OSRM sem rota")
	}
	ordem := ordenadosPor(len(pontos), func(i int) int { return r.Waypoints[i].Indice })
	if ordem[0] != 0 {
		return Otimizada{}, errors.New("OSRM não partiu do primeiro ponto")
	}
	res := Otimizada{Ordem: ordem, Km: float64(int(r.Trips[0].Distancia/100+0.5)) / 10, Minutos: int(r.Trips[0].Duracao/60 + 0.5), Provedor: "osrm"}
	if legs := r.Trips[0].Legs; len(legs) == len(pontos)-1 {
		for _, l := range legs {
			res.Trechos = append(res.Trechos, Trecho{Km: l.Distancia / 1000, Minutos: l.Duracao / 60})
		}
	} else {
		res.Trechos = trechosDaOrdem(pontos, ordem)
	}
	return res, nil
}

// Falso responde sem rede, com resultados fixos: as coordenadas vêm de um cálculo sobre o texto do endereço (ao redor de Salvador),
// a não ser que um teste fixe o ponto de um endereço com Fixar. Só liga com NITROUS_MAPAS_FAKE (nunca em produção).
type Falso struct {
	mu        sync.Mutex
	fixos     map[string]Ponto
	Consultas int  // quantas vezes Geocodificar foi chamado (os testes conferem o cache)
	Falha     bool // faz Geocodificar devolver erro (serviço fora do ar)
}

// Fixar faz todo endereço que contenha o trecho (sem diferenciar maiúsculas) cair no ponto dado. NaoAchar: ponto zerado.
func (f *Falso) Fixar(trecho string, p Ponto) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fixos == nil {
		f.fixos = map[string]Ponto{}
	}
	f.fixos[strings.ToLower(trecho)] = p
}

func (f *Falso) Geocodificar(_ context.Context, endereco string) (Ponto, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Consultas++
	if f.Falha {
		return Ponto{}, false, errors.New("serviço de mapas indisponível")
	}
	if strings.TrimSpace(endereco) == "" {
		return Ponto{}, false, nil
	}
	baixo := strings.ToLower(endereco)
	for trecho, p := range f.fixos {
		if strings.Contains(baixo, trecho) {
			if p == (Ponto{}) {
				return Ponto{}, false, nil
			}
			return p, true, nil
		}
	}
	h := fnv.New32a()
	h.Write([]byte(baixo))
	v := h.Sum32()
	return Ponto{-12.9714 + (float64(v%2000)-1000)/20000, -38.5014 + (float64((v/2000)%2000)-1000)/20000}, true, nil
}

func (f *Falso) Otimizar(_ context.Context, pontos []Ponto) (Otimizada, error) {
	ordem, km, min := ordemPorProximidade(pontos)
	return Otimizada{Ordem: ordem, Km: km, Minutos: min, Provedor: "proximidade", Trechos: trechosDaOrdem(pontos, ordem)}, nil
}
