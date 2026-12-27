package entregas

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
)

// TEST-118: a prova de entrega (foto e assinatura) e as funções puras do pacote. Os tamanhos-limite estão escritos em bytes
// (2,5 MB = 2.560.000; 256 KB = 262.144) e não vêm das constantes do código.
const (
	limiteFoto       = 2_560_000
	limiteAssinatura = 262_144
)

func dataURL(cab string, b []byte) string { return cab + "," + base64.StdEncoding.EncodeToString(b) }

// preenche devolve o prefixo (assinatura do formato) seguido de zeros até n bytes.
func preenche(prefixo []byte, n int) []byte {
	b := make([]byte, n)
	copy(b, prefixo)
	return b
}

func webp(n int) []byte {
	b := preenche([]byte("RIFF"), n)
	copy(b[8:], "WEBP")
	return b
}

func TestLerFoto(t *testing.T) {
	jpeg16 := preenche([]byte{0xff, 0xd8, 0xff}, 16)
	png16 := preenche([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 16)

	validas := []struct {
		nome string
		url  string
		tipo string
		n    int
	}{
		{"JPEG", dataURL("data:image/jpeg;base64", jpeg16), "image/jpeg", 16},
		{"PNG", dataURL("data:image/png;base64", png16), "image/png", 16},
		{"WebP", dataURL("data:image/webp;base64", webp(16)), "image/webp", 16},
		{"aparada", "  " + dataURL("data:image/jpeg;base64", jpeg16) + "\n", "image/jpeg", 16},
		{"no limite de 2,5 MB", dataURL("data:image/jpeg;base64", preenche([]byte{0xff, 0xd8, 0xff}, limiteFoto)), "image/jpeg", limiteFoto},
		// o tipo vem dos bytes, não do cabeçalho do data URL (fixa o comportamento como está)
		{"cabeçalho diz gif e os bytes são JPEG", dataURL("data:image/gif;base64", jpeg16), "image/jpeg", 16},
	}
	for _, c := range validas {
		f := apperr.Fields{}
		b, tipo := lerFoto(f, "foto", c.url)
		if len(f) != 0 || tipo != c.tipo || len(b) != c.n {
			t.Errorf("%s: tipo %q, %d bytes, erros %v; esperava %q e %d bytes sem erro", c.nome, tipo, len(b), f, c.tipo, c.n)
		}
	}

	f := apperr.Fields{}
	if b, tipo := lerFoto(f, "foto", "   "); b != nil || tipo != "" || len(f) != 0 {
		t.Errorf("foto vazia não é erro e não devolve nada: %v %q %v", b, tipo, f)
	}

	invalidas := []struct{ nome, url, msg string }{
		{"sem vírgula", "data:image/jpeg;base64" + base64.StdEncoding.EncodeToString(jpeg16), "A foto deve ser uma imagem (data URL base64)."},
		{"não é imagem", dataURL("data:text/plain;base64", jpeg16), "A foto deve ser uma imagem (data URL base64)."},
		{"sem base64 no cabeçalho", dataURL("data:image/jpeg", jpeg16), "A foto deve ser uma imagem (data URL base64)."},
		{"URL comum", "https://exemplo.test/foto.jpg", "A foto deve ser uma imagem (data URL base64)."},
		{"base64 quebrado", "data:image/jpeg;base64,@@@@", "A foto não é uma imagem válida."},
		{"15 bytes (menos de 16)", dataURL("data:image/jpeg;base64", preenche([]byte{0xff, 0xd8, 0xff}, 15)), "A foto não é uma imagem válida."},
		{"sem dados", "data:image/jpeg;base64,", "A foto não é uma imagem válida."},
		{"bytes que não são de imagem", dataURL("data:image/jpeg;base64", preenche([]byte("GIF89a"), 32)), "A foto deve ser JPEG, PNG ou WebP."},
		{"RIFF que não é WebP", dataURL("data:image/webp;base64", bytes.Replace(webp(16), []byte("WEBP"), []byte("WAVE"), 1)), "A foto deve ser JPEG, PNG ou WebP."},
		{"acima de 2,5 MB", dataURL("data:image/jpeg;base64", preenche([]byte{0xff, 0xd8, 0xff}, limiteFoto+1)), "A foto é grande demais (até 2,5 MB)."},
	}
	for _, c := range invalidas {
		f := apperr.Fields{}
		b, tipo := lerFoto(f, "foto", c.url)
		if b != nil || tipo != "" || f["foto"] != c.msg || len(f) != 1 {
			t.Errorf("%s: devolveu %d bytes, %q e erros %v; esperava recusa com %q", c.nome, len(b), tipo, f, c.msg)
		}
	}
}

func TestLerAssinatura(t *testing.T) {
	cabPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	const pre = "data:image/png;base64"

	for _, n := range []int{8, 100, limiteAssinatura} {
		f := apperr.Fields{}
		if b := lerAssinatura(f, dataURL(pre, preenche(cabPNG, n))); len(b) != n || len(f) != 0 {
			t.Errorf("PNG de %d bytes: veio %d bytes e erros %v", n, len(b), f)
		}
	}
	f := apperr.Fields{}
	if b := lerAssinatura(f, " \n"); b != nil || len(f) != 0 {
		t.Errorf("assinatura vazia não é erro: %v %v", b, f)
	}

	invalidas := []struct{ nome, url, msg string }{
		{"JPEG", dataURL("data:image/jpeg;base64", preenche([]byte{0xff, 0xd8, 0xff}, 32)), "A assinatura deve ser um PNG (data URL)."},
		{"sem vírgula", "data:image/png;base64" + base64.StdEncoding.EncodeToString(preenche(cabPNG, 32)), "A assinatura deve ser um PNG (data URL)."},
		{"base64 quebrado", pre + ",@@@@", "A imagem da assinatura não é um PNG válido."},
		{"bytes que não são PNG", dataURL(pre, preenche([]byte("GIF89a"), 32)), "A imagem da assinatura não é um PNG válido."},
		{"PNG cortado na assinatura", dataURL(pre, cabPNG[:7]), "A imagem da assinatura não é um PNG válido."},
		{"vazio depois da vírgula", pre + ",", "A imagem da assinatura não é um PNG válido."},
		{"acima de 256 KB", dataURL(pre, preenche(cabPNG, limiteAssinatura+1)), "A imagem da assinatura é grande demais (até 256 KB)."},
	}
	for _, c := range invalidas {
		f := apperr.Fields{}
		if b := lerAssinatura(f, c.url); b != nil || f["assinatura"] != c.msg || len(f) != 1 {
			t.Errorf("%s: devolveu %d bytes e erros %v; esperava recusa com %q", c.nome, len(b), f, c.msg)
		}
	}
}

func TestEnderecoDaParadaPedidoOuCadastro(t *testing.T) {
	cad := enderecoParada{Logradouro: "Rua do Cadastro", Numero: "10", Bairro: "Centro", Cidade: "Campinas", UF: "SP", CEP: "13000000"}

	for _, c := range []struct {
		nome string
		json string
		quer enderecoParada
		usou bool
	}{
		{"completo no pedido", `{"logradouro":"Rua do Pedido","numero":"55","bairro":"Vila Nova","cidade":"Santos","uf":"SP","cep":"11000000"}`,
			enderecoParada{Logradouro: "Rua do Pedido", Numero: "55", Bairro: "Vila Nova", Cidade: "Santos", UF: "SP", CEP: "11000000"}, true},
		// o endereço do pedido não é completado com o do cadastro: o que faltar nele fica vazio (como está)
		{"só com logradouro", `{"logradouro":"Rua do Pedido"}`, enderecoParada{Logradouro: "Rua do Pedido"}, true},
		{"chaves em maiúsculas (o decoder ignora a caixa)", `{"Logradouro":"Rua X","CEP":"1"}`, enderecoParada{Logradouro: "Rua X", CEP: "1"}, true},
		{"logradouro só com espaços", `{"logradouro":"   ","cidade":"Santos"}`, cad, false},
		{"sem logradouro", `{"cidade":"Santos"}`, cad, false},
		{"objeto vazio", `{}`, cad, false},
		{"null", `null`, cad, false},
		{"JSON inválido", `{"logradouro":`, cad, false},
		{"não é objeto", `"Rua"`, cad, false},
		{"campo com tipo errado", `{"logradouro":5}`, cad, false},
		{"vazio", ``, cad, false},
	} {
		got, usou := enderecoDaParada([]byte(c.json), cad)
		if got != c.quer || usou != c.usou {
			t.Errorf("%s: veio %+v (pedido=%v); esperava %+v (pedido=%v)", c.nome, got, usou, c.quer, c.usou)
		}
	}
	if got, usou := enderecoDaParada(nil, cad); got != cad || usou {
		t.Errorf("sem JSON usa o cadastro: %+v %v", got, usou)
	}
}

func TestMaxTempo(t *testing.T) {
	base := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	a, b, c := base, base.Add(2*time.Hour), base.Add(-time.Hour)
	igual := base.Add(2 * time.Hour)

	if got := maxTempo(); got != nil {
		t.Errorf("sem argumentos devolve nil, veio %v", got)
	}
	if got := maxTempo(nil, nil); got != nil {
		t.Errorf("só nil devolve nil, veio %v", got)
	}
	if got := maxTempo(&a); got != &a {
		t.Errorf("um valor só devolve ele mesmo")
	}
	if got := maxTempo(&a, &b, &c); got != &b {
		t.Errorf("esperava o de +2 h, veio %v", got)
	}
	if got := maxTempo(nil, &c, nil, &a); got != &a {
		t.Errorf("os nil são ignorados; esperava o de 12:00, veio %v", got)
	}
	if got := maxTempo(&c, &a, &b); got != &b {
		t.Errorf("a ordem dos argumentos não muda o maior; veio %v", got)
	}
	// empate: fica o primeiro que apareceu (After é estrito)
	if got := maxTempo(&b, &igual); got != &b {
		t.Errorf("em empate fica o primeiro")
	}
}

func TestParseDia(t *testing.T) {
	for _, c := range []struct{ nome, in, quer string }{
		{"data válida", "2026-03-17", "2026-03-17"},
		{"aparada", "  2026-03-17\t", "2026-03-17"},
		{"29 de fevereiro em ano bissexto", "2028-02-29", "2028-02-29"},
		{"vazio", "", ""},
		{"só espaços", "   ", ""},
	} {
		got, err := parseDia("prazo_de", c.in)
		if err != nil || got != c.quer {
			t.Errorf("%s: parseDia(%q) = %q, %v; esperava %q", c.nome, c.in, got, err, c.quer)
		}
	}
	for _, in := range []string{"17/03/2026", "2026-02-30", "2026-02-29", "2026-3-7", "ontem", "2026-03-17T10:00:00"} {
		got, err := parseDia("prazo_de", in)
		ae, ok := apperr.As(err)
		if got != "" || !ok || ae.Kind != apperr.KindInvalid || ae.Fields["prazo_de"] != "Use AAAA-MM-DD." || len(ae.Fields) != 1 {
			t.Errorf("parseDia(%q) = %q, %v; esperava recusa só no campo prazo_de com «Use AAAA-MM-DD.»", in, got, err)
		}
	}
}
