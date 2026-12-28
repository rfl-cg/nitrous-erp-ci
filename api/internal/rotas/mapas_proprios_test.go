package rotas

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Nenhum teste fala com servidor real: Valhalla e Photon são servidores de mentira.

func TestValhallaOtimizaReordenaEMapeiaIndices(t *testing.T) {
	var pedido struct {
		Locations []vLocal `json:"locations"`
		Costing   string   `json:"costing"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/optimized_route" {
			t.Errorf("chamada inesperada %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &pedido)
		// o servidor recebeu [0, 1, 3, 2(mais longe)]; devolve a ordem 0 → 3 → 1 → último
		w.Write([]byte(`{"trip":{"status":0,"summary":{"length":12.34,"time":1500},"locations":[{"original_index":0},{"original_index":2},{"original_index":1},{"original_index":3}]}}`))
	}))
	defer srv.Close()
	v := NovoValhalla(ConfigMapas{ValhallaURL: srv.URL + "/"})
	ps := []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}} // o mais longe do primeiro é o índice 1
	r, err := v.Otimizar(context.Background(), ps)
	if err != nil || r.Provedor != "valhalla" || r.Km != 12.3 || r.Minutos != 25 {
		t.Fatalf("valhalla: %+v %v", r, err)
	}
	if pedido.Costing != "auto" || len(pedido.Locations) != 4 || pedido.Locations[3].Lon != 0.05 {
		t.Fatalf("o mais longe devia ir por último: %+v", pedido)
	}
	// enviado: [0, 2, 3, 1]; original_index 0,2,1,3 → índices 0, 3, 2, 1
	esperado := []int{0, 3, 2, 1}
	for i := range esperado {
		if r.Ordem[i] != esperado[i] {
			t.Fatalf("ordem %v", r.Ordem)
		}
	}
}

func TestValhallaPlanoBEmErroTimeoutEPoucosPontos(t *testing.T) {
	modo := "erro"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch modo {
		case "erro":
			http.Error(w, "fora", http.StatusBadGateway)
		case "lento":
			time.Sleep(300 * time.Millisecond) // espera:ok servidor falso lento: a latência de 300 ms é o que o teste de timeout exige
		case "lixo":
			w.Write([]byte(`{"trip":{"status":0,"summary":{},"locations":[{"original_index":0},{"original_index":0},{"original_index":1},{"original_index":2}]}}`))
		case "status":
			w.Write([]byte(`{"trip":{"status":171,"locations":[]}}`))
		}
	}))
	defer srv.Close()
	v := NovoValhalla(ConfigMapas{ValhallaURL: srv.URL})
	ps := []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}}
	for _, m := range []string{"erro", "lixo", "status"} {
		modo = m
		r, err := v.Otimizar(context.Background(), ps)
		if err != nil || r.Provedor != "proximidade" || r.Ordem[0] != 0 || len(r.Ordem) != 4 {
			t.Fatalf("%s: %+v %v", m, r, err)
		}
	}
	modo = "lento"
	ctx, cancela := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancela()
	if r, _ := v.Otimizar(ctx, ps); r.Provedor != "proximidade" {
		t.Fatalf("timeout: %s", r.Provedor)
	}
	// com 3 pontos pergunta (e cai no plano B se o serviço falhar); com menos de 3 nem pergunta, como o OSM
	modo = "erro"
	if r, _ := v.Otimizar(context.Background(), ps[:3]); r.Provedor != "proximidade" {
		t.Fatalf("3 pontos com erro: %s", r.Provedor)
	}
	vazio := NovoValhalla(ConfigMapas{ValhallaURL: "http://127.0.0.1:1"})
	r, err := vazio.Otimizar(context.Background(), ps[:2])
	if err != nil || r.Provedor != "proximidade" || r.Minutos != 0 || len(r.Ordem) != 2 || r.Km <= 0 {
		t.Fatalf("2 pontos: %+v %v", r, err)
	}
	// o erro de rede chega a quem chama Rota/Matriz
	if _, _, err := v.Rota(context.Background(), ps[:2]); err == nil {
		t.Fatal("Rota devia falhar com 502")
	}
}

func TestValhallaRotaEMatriz(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/route":
			w.Write([]byte(`{"trip":{"status":0,"summary":{"length":5.04,"time":600}}}`))
		case "/sources_to_targets":
			w.Write([]byte(`{"sources_to_targets":[[{"distance":0.0,"time":0},{"distance":3.2,"time":420}],[{"distance":3.3,"time":430},{"distance":null,"time":null}]]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	v := NovoValhalla(ConfigMapas{ValhallaURL: srv.URL})
	km, min, err := v.Rota(context.Background(), []Ponto{{0, 0}, {0, 0.1}})
	if err != nil || km != 5 || min != 10 {
		t.Fatalf("rota: %v %v %v", km, min, err)
	}
	ps := []Ponto{{0, 0}, {0, 0.1}}
	kms, mins, err := v.Matriz(context.Background(), ps, ps)
	if err != nil || kms[0][1] != 3.2 || mins[0][1] != 7 || mins[1][1] != -1 || kms[1][1] != -1 {
		t.Fatalf("matriz: %v %v %v", kms, mins, err)
	}
	if _, _, err := v.Matriz(context.Background(), ps[:1], ps); err == nil {
		t.Fatal("matriz incompleta devia falhar")
	}
}

func TestPhotonGeocodificaEReverso(t *testing.T) {
	var consulta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		consulta = r.URL.RawQuery
		switch {
		case r.URL.Path == "/api" && r.URL.Query().Get("q") == "Nada":
			w.Write([]byte(`{"type":"FeatureCollection","features":[]}`))
		case r.URL.Path == "/api" && r.URL.Query().Get("q") == "Quebrado":
			w.Write([]byte(`{"features":[{"geometry":{"coordinates":[1]},"properties":{}}]}`))
		case r.URL.Path == "/api":
			// o primeiro resultado é de outro país e deve ser ignorado
			w.Write([]byte(`{"features":[{"geometry":{"coordinates":[-9.1,38.7]},"properties":{"countrycode":"PT"}},{"geometry":{"coordinates":[-38.5014,-12.9714]},"properties":{"countrycode":"BR","name":"Rua das Acácias"}}]}`))
		case r.URL.Path == "/reverse":
			w.Write([]byte(`{"features":[{"geometry":{"coordinates":[-38.5,-12.97]},"properties":{"street":"Rua das Acácias","housenumber":"120","name":"Rua das Acácias","city":"Salvador","state":"Bahia","postcode":"40000-000"}}]}`))
		default:
			http.Error(w, "x", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	p := NovoPhoton(ConfigMapas{PhotonURL: srv.URL})
	ctx := context.Background()
	pt, achou, err := p.Geocodificar(ctx, "Rua das Acácias, 120, Salvador")
	if err != nil || !achou || pt.Lat != -12.9714 || pt.Lng != -38.5014 {
		t.Fatalf("achou: %v %v %v", pt, achou, err)
	}
	if !strings.Contains(consulta, "bbox=") || !strings.Contains(consulta, "Ac%C3%A1cias") {
		t.Fatalf("consulta: %s", consulta)
	}
	if _, achou, err = p.Geocodificar(ctx, "Nada"); err != nil || achou {
		t.Fatalf("sem resultado: %v %v", achou, err)
	}
	if _, achou, _ = p.Geocodificar(ctx, "  "); achou {
		t.Fatal("vazio não consulta")
	}
	if _, _, err = p.Geocodificar(ctx, "Quebrado"); err == nil {
		t.Fatal("coordenada faltando devia dar erro")
	}
	end, ok, err := p.Reverso(ctx, Ponto{-12.97, -38.5})
	if err != nil || !ok || end != "Rua das Acácias 120, Salvador, Bahia, 40000-000" {
		t.Fatalf("reverso: %q %v %v", end, ok, err)
	}
}

func TestPhotonErroETimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "lento" {
			time.Sleep(300 * time.Millisecond) // espera:ok servidor falso lento: a latência de 300 ms é o que o teste de timeout exige
		}
		http.Error(w, "fora", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	p := NovoPhoton(ConfigMapas{PhotonURL: srv.URL})
	if _, _, err := p.Geocodificar(context.Background(), "x"); err == nil {
		t.Fatal("503 devia dar erro")
	}
	ctx, cancela := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancela()
	if _, _, err := p.Geocodificar(ctx, "lento"); err == nil {
		t.Fatal("timeout devia dar erro")
	}
}

func TestNovosMapasEscolhePorProvedor(t *testing.T) {
	if m, _ := NovosMapas(ConfigMapas{}); func() bool { _, ok := m.(*OSM); return !ok }() {
		t.Fatalf("padrão deve continuar OSM: %T", m)
	}
	if m, _ := NovosMapas(ConfigMapas{Roteador: "OSRM", Geocodificador: "nominatim"}); func() bool { _, ok := m.(*OSM); return !ok }() {
		t.Fatalf("osrm+nominatim explícitos: %T", m)
	}
	m, _ := NovosMapas(ConfigMapas{Roteador: "valhalla", Geocodificador: "photon", ValhallaURL: "http://v", PhotonURL: "http://p"})
	c, ok := m.(*Combinado)
	if !ok {
		t.Fatalf("%T", m)
	}
	if _, ok := c.Rota.(*Valhalla); !ok {
		t.Fatalf("rota %T", c.Rota)
	}
	if _, ok := c.Geo.(*Photon); !ok {
		t.Fatalf("geo %T", c.Geo)
	}
	m, _ = NovosMapas(ConfigMapas{Roteador: "valhalla", ValhallaURL: "http://v"})
	if c := m.(*Combinado); func() bool { _, ok := c.Geo.(*OSM); return !ok }() {
		t.Fatalf("só o roteador trocou: %T", c.Geo)
	}
	if m, _ := NovosMapas(ConfigMapas{Falso: true, Roteador: "valhalla"}); func() bool { _, ok := m.(*Falso); return !ok }() {
		t.Fatalf("o falso vence: %T", m)
	}
}

func TestValhallaConsultaComTresPontos(t *testing.T) {
	chamou := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamou = true
		w.Write([]byte(`{"trip":{"status":0,"summary":{"length":3.0,"time":300},"locations":[{"original_index":0},{"original_index":1},{"original_index":2}]}}`))
	}))
	defer srv.Close()
	r, err := NovoValhalla(ConfigMapas{ValhallaURL: srv.URL}).Otimizar(context.Background(), []Ponto{{0, 0}, {0, 0.01}, {0, 0.05}})
	if err != nil || !chamou || r.Provedor != "valhalla" || r.Minutos != 5 {
		t.Fatalf("3 pontos: %+v %v chamou=%v", r, err, chamou)
	}
}

func TestNovosMapasSemURLVoltaAoPadrao(t *testing.T) {
	m, _ := NovosMapas(ConfigMapas{Roteador: "valhalla", Geocodificador: "photon"})
	c := m.(*Combinado)
	if _, ok := c.Rota.(*OSM); !ok {
		t.Fatalf("rota %T", c.Rota)
	}
	if _, ok := c.Geo.(*OSM); !ok {
		t.Fatalf("geo %T", c.Geo)
	}
}

func TestValhallaOtimizaDevolveAsPernasDaRota(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"trip":{"status":0,"summary":{"length":12.34,"time":1500},"locations":[{"original_index":0},{"original_index":2},{"original_index":1},{"original_index":3}],"legs":[{"summary":{"length":4,"time":600}},{"summary":{"length":3.34,"time":300}},{"summary":{"length":5,"time":600}}]}}`))
	}))
	defer srv.Close()
	v := NovoValhalla(ConfigMapas{ValhallaURL: srv.URL})
	r, err := v.Otimizar(context.Background(), []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}})
	if err != nil || len(r.Trechos) != 3 || r.Trechos[0].Km != 4 || r.Trechos[0].Minutos != 10 || r.Trechos[1].Minutos != 5 || r.Trechos[2].Km != 5 {
		t.Fatalf("pernas do valhalla: %+v %v", r, err)
	}
	// sem as pernas na resposta, estima pela ordem (linha reta)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"trip":{"status":0,"summary":{"length":12.34,"time":1500},"locations":[{"original_index":0},{"original_index":2},{"original_index":1},{"original_index":3}]}}`))
	}))
	defer srv2.Close()
	r, err = NovoValhalla(ConfigMapas{ValhallaURL: srv2.URL}).Otimizar(context.Background(), []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}})
	if err != nil || len(r.Trechos) != 3 {
		t.Fatalf("pernas estimadas: %+v %v", r, err)
	}
	// plano B do Valhalla (servidor fora) também traz as pernas
	r, _ = NovoValhalla(ConfigMapas{}).Otimizar(context.Background(), []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}})
	if r.Provedor != "proximidade" || len(r.Trechos) != 3 {
		t.Fatalf("plano B: %+v", r)
	}
}

func TestPhotonFixtureGravadaEViesDaLoja(t *testing.T) {
	corpo, err := os.ReadFile("testdata/photon_rua_acacias.json")
	if err != nil {
		t.Fatal(err)
	}
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Write(corpo)
	}))
	defer srv.Close()
	ph := NovoPhoton(ConfigMapas{PhotonURL: srv.URL})
	p, achou, err := ph.Geocodificar(context.Background(), "Rua das Acácias, Pituba, Salvador")
	if err != nil || !achou || p.Lat != -12.9871 || p.Lng != -38.4631 {
		t.Fatalf("fixture: %+v %v %v", p, achou, err)
	}
	if query.Get("lat") != "" || query.Get("bbox") == "" {
		t.Fatalf("sem viés não manda lat/lon: %v", query)
	}
	if _, _, err = ph.Geocodificar(ComVies(context.Background(), Ponto{-12.97, -38.50}), "Rua das Acácias"); err != nil {
		t.Fatal(err)
	}
	if query.Get("lat") != "-12.970000" || query.Get("lon") != "-38.500000" {
		t.Fatalf("viés da loja: %v", query)
	}
	// ponto zerado ou inválido não vira viés
	if _, ok := viesDe(ComVies(context.Background(), Ponto{})); ok {
		t.Fatal("ponto zerado não é viés")
	}
}

func TestCombinadoPhotonComErroCaiNoNominatim(t *testing.T) {
	var nominatim atomic.Int32
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nominatim.Add(1)
		w.Write([]byte(`[{"lat":"-12.5","lon":"-38.5"}]`))
	}))
	defer nom.Close()
	modo := "erro"
	ph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if modo == "erro" {
			http.Error(w, "fora", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"features":[]}`))
	}))
	defer ph.Close()
	m, _ := NovosMapas(ConfigMapas{Geocodificador: "photon", PhotonURL: ph.URL, NominatimURL: nom.URL})
	comb := m.(*Combinado)
	comb.Reserva.(*OSM).intervalo = 0
	p, achou, err := m.Geocodificar(context.Background(), "Rua A, Salvador")
	if err != nil || !achou || p.Lat != -12.5 || comb.Fallbacks() != 1 || nominatim.Load() != 1 {
		t.Fatalf("fallback: %+v %v %v fallbacks=%d", p, achou, err, comb.Fallbacks())
	}
	// «não achou» do Photon NÃO é erro: não cai no Nominatim
	modo = "vazio"
	if _, achou, err = m.Geocodificar(context.Background(), "Rua B"); err != nil || achou || comb.Fallbacks() != 1 || nominatim.Load() != 1 {
		t.Fatalf("não achou não faz fallback: %v %v fallbacks=%d", achou, err, comb.Fallbacks())
	}
}

func TestPhotonSaudeParaOReadyz(t *testing.T) {
	ok := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" || !ok {
			http.Error(w, "fora", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"status":"Ok","import_date":"2026-12-01T00:00:00Z"}`))
	}))
	defer srv.Close()
	m, _ := NovosMapas(ConfigMapas{Geocodificador: "photon", PhotonURL: srv.URL})
	s := m.(interface {
		Saude(context.Context) (bool, error)
	})
	if temSaude, err := s.Saude(context.Background()); !temSaude || err != nil {
		t.Fatalf("saudável: %v %v", temSaude, err)
	}
	ok = false
	if temSaude, err := s.Saude(context.Background()); !temSaude || err == nil {
		t.Fatalf("fora do ar devia dar erro: %v %v", temSaude, err)
	}
}

func TestCombinadoContextoCanceladoNaoFazFallback(t *testing.T) {
	var nominatim atomic.Int32
	nom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nominatim.Add(1)
		w.Write([]byte(`[]`))
	}))
	defer nom.Close()
	ph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "fora", http.StatusBadGateway) }))
	defer ph.Close()
	m, _ := NovosMapas(ConfigMapas{Geocodificador: "photon", PhotonURL: ph.URL, NominatimURL: nom.URL})
	ctx, cancela := context.WithCancel(context.Background())
	cancela()
	if _, _, err := m.Geocodificar(ctx, "Rua A"); err == nil {
		t.Fatal("contexto cancelado devia dar erro")
	}
	if n := m.(*Combinado).Fallbacks(); n != 0 || nominatim.Load() != 0 {
		t.Fatalf("sem fallback com contexto cancelado: fallbacks=%d nominatim=%d", n, nominatim.Load())
	}
}

// MAPA-01: o endereço do PMTiles sai por DadosDoMapa/PMTilesDoMapa (entregas) e vazio mantém o mapa raster.
func TestServicePMTilesDoMapa(t *testing.T) {
	s := New(nil, nil, "https://tiles.exemplo/{z}/{x}/{y}.png")
	if tiles, _ := s.DadosDoMapa(); tiles == "" || s.PMTilesDoMapa() != "" {
		t.Fatalf("sem PMTiles: tiles=%q pmtiles=%q", tiles, s.PMTilesDoMapa())
	}
	if got := s.ComPMTiles("https://mapas.exemplo/brasil.pmtiles").PMTilesDoMapa(); got != "https://mapas.exemplo/brasil.pmtiles" {
		t.Fatalf("pmtiles = %q", got)
	}
}
