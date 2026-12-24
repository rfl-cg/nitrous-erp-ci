package rotas

import "testing"

// TEST-128: `avaliar`, a prova de visita. Distâncias ao longo de um meridiano (1° de latitude = 111.194,9 m com o raio de
// 6.371 km): 0,0005° = 55,6 → 56 m; 0,001° = 111,2 → 111 m; 0,01° = 1.111,9 → 1.112 m.

func TestAvaliarProvaDeVisita(t *testing.T) {
	const lat0, lng0 = -23.5, -46.6
	cfg := ConfigRotasVisita{RaioPadraoM: 150, PrecisaoMaxM: 100}
	num := func(v float64) *float64 { return &v }
	// visita a `dLat` graus do ponto do cliente, com a precisão informada (nil = o aparelho não informou)
	em := func(dLat float64, precisao *float64, definir bool) VisitaInput {
		return VisitaInput{Lat: num(lat0 + dLat), Lng: num(lng0), PrecisaoM: precisao, DefinirAncora: definir}
	}
	cliente := func(origem string, raio int) *AncoraCliente {
		return &AncoraCliente{Lat: lat0, Lng: lng0, Origem: origem, RaioEfetivoM: raio}
	}
	geo, manual := cliente("geocodificada", 150), cliente("manual", 150)

	casos := []struct {
		nome    string
		in      VisitaInput
		ancora  *AncoraCliente
		cfg     ConfigRotasVisita
		status  string
		motivo  string
		dist    int // -1 = sem distância
		raio    int
		definir bool
	}{
		{"sem GPS, sem ponto do cliente", VisitaInput{}, nil, cfg, "contestada", "sem_gps", -1, 150, false},
		{"sem GPS usa o raio do cliente", VisitaInput{DefinirAncora: true}, cliente("manual", 300), cfg, "contestada", "sem_gps", -1, 300, false},
		{"só a latitude conta como sem GPS", VisitaInput{Lat: num(lat0), PrecisaoM: num(5), DefinirAncora: true}, nil, cfg, "contestada", "sem_gps", -1, 150, false},

		{"cliente sem ponto", em(0, num(5), false), nil, cfg, "contestada", "sem_ancora", -1, 150, false},
		{"estou na porta cria o ponto", em(0, num(10), true), nil, cfg, "contestada", "ancora_nova", -1, 150, true},
		{"ponto novo aceita precisão de 50 m", em(0, num(50), true), nil, cfg, "contestada", "ancora_nova", -1, 150, true},
		{"ponto novo recusa precisão acima de 50 m", em(0, num(50.5), true), nil, cfg, "contestada", "sem_ancora", -1, 150, false},
		{"ponto novo recusa sem precisão", em(0, nil, true), nil, cfg, "contestada", "sem_ancora", -1, 150, false},
		{"limite da empresa abaixo de 50 m manda no ponto novo", em(0, num(40), true), nil,
			ConfigRotasVisita{RaioPadraoM: 150, PrecisaoMaxM: 30}, "contestada", "sem_ancora", -1, 150, false},

		{"dentro do raio", em(0.001, num(10), false), geo, cfg, "normal", "", 111, 150, false},
		{"na beira do raio ainda vale", em(0.001, num(10), false), cliente("manual", 111), cfg, "normal", "", 111, 111, false},
		{"um metro fora", em(0.001, num(10), false), cliente("manual", 110), cfg, "contestada", "fora_do_raio", 111, 110, false},
		{"raio próprio do cliente vale sobre o da empresa", em(0.01, num(10), false), cliente("manual", 2000), cfg, "normal", "", 1112, 2000, false},
		{"precisão no limite é aceita", em(0.0005, num(100), false), geo, cfg, "normal", "", 56, 150, false},
		{"precisão ruim contesta mesmo dentro do raio", em(0.0005, num(101), false), geo, cfg, "contestada", "gps_impreciso", 56, 150, false},
		{"sem precisão contesta", em(0.0005, nil, false), geo, cfg, "contestada", "gps_impreciso", 56, 150, false},
		{"precisão ruim vem antes de fora do raio", em(0.01, num(500), true), geo, cfg, "contestada", "gps_impreciso", 1112, 150, false},

		{"fora do raio", em(0.01, num(10), false), geo, cfg, "contestada", "fora_do_raio", 1112, 150, false},
		{"estou na porta corrige o ponto do endereço", em(0.01, num(10), true), geo, cfg, "contestada", "ancora_corrigida", 1112, 150, true},
		{"ponto marcado pelo gestor não é corrigido", em(0.01, num(10), true), manual, cfg, "contestada", "fora_do_raio", 1112, 150, false},
		{"ponto de check-in não é corrigido", em(0.01, num(10), true), cliente("checkin", 150), cfg, "contestada", "fora_do_raio", 1112, 150, false},
		{"correção exige precisão de até 50 m", em(0.01, num(60), true), geo, cfg, "contestada", "fora_do_raio", 1112, 150, false},
		{"dentro do raio não troca o ponto", em(0.0005, num(10), true), geo, cfg, "normal", "", 56, 150, false},
	}
	for _, c := range casos {
		status, motivo, dist, raio, definir := avaliar(c.in, c.ancora, c.cfg)
		d := -1
		if dist != nil {
			d = *dist
		}
		if status != c.status || motivo != c.motivo || d != c.dist || raio != c.raio || definir != c.definir {
			t.Errorf("%s: (%s, %q, dist %d, raio %d, definir %v), esperado (%s, %q, dist %d, raio %d, definir %v)",
				c.nome, status, motivo, d, raio, definir, c.status, c.motivo, c.dist, c.raio, c.definir)
		}
	}
}
