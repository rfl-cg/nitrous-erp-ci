package ibge

import "testing"

func TestTabela(t *testing.T) {
	if n := len(Todos()); n != 5571 {
		t.Fatalf("esperava 5571 municípios, veio %d", n)
	}
	for _, m := range Todos() {
		if len(m.Codigo) != 7 || len(m.UF) != 2 || m.Nome == "" {
			t.Fatalf("linha inválida: %+v", m)
		}
	}
}

func TestBuscar(t *testing.T) {
	casos := []struct{ uf, nome, cod string }{
		{"SP", "São Paulo", "3550308"},
		{"SP", "Sao Paulo", "3550308"},
		{"sp", " SAO  PAULO ", "3550308"},
		{"BA", "feira de santana", "2910800"},
		{"SP", "Santa Bárbara d'Oeste", "3545803"},
		{"SP", "santa barbara d oeste", "3545803"},
		{"MG", "Santa Bárbara do Leste", "3157252"},
		{"RJ", "Rio de Janeiro", "3304557"},
		{"BA", "Salvador", "2927408"},
	}
	for _, c := range casos {
		m, r := Buscar(c.uf, c.nome)
		if r != Achou || m.Codigo != c.cod {
			t.Errorf("Buscar(%q,%q) = %+v %v, esperava %s", c.uf, c.nome, m, r, c.cod)
		}
	}
	if _, r := Buscar("SP", "Cidade Inexistente"); r != NaoAchou {
		t.Errorf("cidade inexistente deveria não achar")
	}
	if _, r := Buscar("SP", ""); r != NaoAchou {
		t.Errorf("nome vazio deveria não achar")
	}
}

func TestHomonimosEAmbiguo(t *testing.T) {
	// "Bom Jesus" existe em vários estados: sem UF é ambíguo, com UF acha um.
	if _, r := Buscar("", "Bom Jesus"); r != Ambiguo {
		t.Errorf("Bom Jesus sem UF deveria ser ambíguo")
	}
	a, ra := Buscar("PB", "Bom Jesus")
	b, rb := Buscar("RS", "Bom Jesus")
	if ra != Achou || rb != Achou || a.Codigo == b.Codigo || a.UF != "PB" || b.UF != "RS" {
		t.Errorf("homônimos por UF: %+v %+v", a, b)
	}
	// "São Paulo" tem o município dos estados SP, AM (de Olivença) etc. com nomes diferentes: único no país.
	if m, r := Buscar("", "São Paulo"); r != Achou || m.UF != "SP" {
		t.Errorf("São Paulo sem UF deveria achar SP: %+v %v", m, r)
	}
	if Preencher("", "Bom Jesus") != "" || Preencher("SP", "Bom Jesus") != "" {
		t.Errorf("Preencher não deve chutar")
	}
	if Preencher("BA", "Salvador") != "2927408" {
		t.Errorf("Preencher Salvador")
	}
}

func TestPesquisar(t *testing.T) {
	r := Pesquisar("BA", "feira", 5)
	if len(r) == 0 || r[0].Nome != "Feira da Mata" && r[0].Nome != "Feira de Santana" {
		t.Fatalf("autocompletar: %+v", r)
	}
	for _, m := range r {
		if m.UF != "BA" {
			t.Errorf("fora da UF: %+v", m)
		}
	}
	if r := Pesquisar("", "sao paulo", 50); len(r) < 3 || r[0].Nome != "São Paulo" && r[0].Nome != "São Paulo das Missões" {
		t.Errorf("sem UF: %+v", r)
	}
	if len(Pesquisar("SP", "", 10)) != 10 {
		t.Errorf("termo vazio deveria listar o estado")
	}
	if len(Pesquisar("SP", "zzzz", 10)) != 0 {
		t.Errorf("termo sem resultado")
	}
}

func TestPorCodigo(t *testing.T) {
	m, ok := PorCodigo("2927408")
	if !ok || m.Nome != "Salvador" || m.UF != "BA" {
		t.Fatalf("%+v %v", m, ok)
	}
	if UFDoCodigo("3550308") != "SP" || UFDoCodigo("1") != "" {
		t.Errorf("UFDoCodigo")
	}
}
