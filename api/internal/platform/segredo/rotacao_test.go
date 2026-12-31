package segredo

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func chaveAleatoria(t *testing.T) []byte {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func anelDeDuas(t *testing.T, antiga, nova []byte) *Cofre {
	t.Helper()
	c, err := DaConfiguracaoAnel(Chaves{Atual: b64(nova), AtualID: 2, Anteriores: "1=" + b64(antiga)}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// O id 1 é o byte de versão do formato antigo: o que já está gravado abre sem mudar nenhum dado.
func TestId1AbreOFormatoAntigo(t *testing.T) {
	k := chaveAleatoria(t)
	b, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(b)
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	antigo := g.Seal(append([]byte{1}, nonce...), nonce, []byte("senha-a1"), []byte("t/l"))

	c, err := Novo(k)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Decifrar(antigo, "t/l"); err != nil || string(got) != "senha-a1" {
		t.Fatalf("abrir dado antigo: %q %v", got, err)
	}
	novo, id, err := c.CifrarComID([]byte("x"), "c")
	if err != nil || id != 1 || novo[0] != 1 {
		t.Fatalf("sem rotação o cofre continua gravando com o id 1: id=%d %v", id, err)
	}
}

func TestChaveNovaAbreODadoDaAntiga(t *testing.T) {
	antiga, nova := chaveAleatoria(t), chaveAleatoria(t)
	so1, _ := Novo(antiga)
	cif, _ := so1.Cifrar([]byte("csc-secreto"), "ctx")

	anel := anelDeDuas(t, antiga, nova)
	if got, err := anel.Decifrar(cif, "ctx"); err != nil || string(got) != "csc-secreto" {
		t.Fatalf("a chave 1 em anteriores abre o que já estava gravado: %q %v", got, err)
	}
	novo, id, err := anel.CifrarComID([]byte("novo"), "ctx")
	if err != nil || id != 2 || novo[0] != 2 || anel.IDAtual() != 2 {
		t.Fatalf("a atual é a 2: id=%d %v", id, err)
	}
	if _, err := so1.Decifrar(novo, "ctx"); err == nil {
		t.Fatal("quem só tem a chave 1 não abre o dado da 2")
	}
	if _, err := anel.Decifrar(cif, "outro"); err == nil {
		t.Fatal("o contexto trocado não pode abrir, nem com a chave certa")
	}
}

func TestRecifrarMudaOIdEPreservaOTexto(t *testing.T) {
	antiga, nova := chaveAleatoria(t), chaveAleatoria(t)
	so1, _ := Novo(antiga)
	cif, _ := so1.Cifrar([]byte("pfx-bytes"), "t/l/pfx")
	anel := anelDeDuas(t, antiga, nova)

	novo, mudou, err := anel.Recifrar(cif, "t/l/pfx")
	if err != nil || !mudou || novo[0] != 2 {
		t.Fatalf("recifrar: mudou=%v id=%d %v", mudou, novo[0], err)
	}
	if got, err := anel.Decifrar(novo, "t/l/pfx"); err != nil || string(got) != "pfx-bytes" {
		t.Fatalf("o texto precisa ser o mesmo: %q %v", got, err)
	}
	if cif[0] != 1 {
		t.Fatal("o original não pode ser alterado")
	}
	// idempotente: já na chave atual, devolve o mesmo
	igual, mudou, err := anel.Recifrar(novo, "t/l/pfx")
	if err != nil || mudou || !bytes.Equal(igual, novo) {
		t.Fatalf("segunda vez não muda nada: mudou=%v %v", mudou, err)
	}
	// o contexto errado não recifra (o texto ficaria amarrado à linha errada)
	if _, _, err := anel.Recifrar(cif, "outra/loja/pfx"); err == nil {
		t.Fatal("contexto trocado não pode recifrar")
	}
}

func TestChaveAnteriorAusenteFalhaComMensagemClara(t *testing.T) {
	antiga, nova := chaveAleatoria(t), chaveAleatoria(t)
	so1, _ := Novo(antiga)
	cif, _ := so1.Cifrar([]byte("segredo"), "ctx")

	semAntiga, err := DaConfiguracaoAnel(Chaves{Atual: b64(nova), AtualID: 2}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = semAntiga.Decifrar(cif, "ctx")
	var ausente *ChaveAusenteError
	if !errors.As(err, &ausente) || ausente.ID != 1 {
		t.Fatalf("esperava ChaveAusenteError do id 1, veio %v", err)
	}
	if !strings.Contains(err.Error(), "NITROUS_FISCAL_KEYS_ANTERIORES") || !strings.Contains(err.Error(), "id 1") {
		t.Fatalf("a mensagem precisa dizer o que fazer: %v", err)
	}
	if _, _, err := semAntiga.Recifrar(cif, "ctx"); !errors.As(err, &ausente) {
		t.Fatalf("recifrar sem a chave antiga falha do mesmo jeito: %v", err)
	}
}

func TestDerivarMantemOAnel(t *testing.T) {
	antiga, nova := chaveAleatoria(t), chaveAleatoria(t)
	so1, _ := Novo(antiga)
	d1, _ := so1.Derivar("nitrous-2fa")
	cif, _ := d1.Cifrar([]byte("totp"), "ctx")

	anel := anelDeDuas(t, antiga, nova)
	d, err := anel.Derivar("nitrous-2fa")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := d.Decifrar(cif, "ctx"); err != nil || string(got) != "totp" {
		t.Fatalf("a subchave da chave 1 continua abrindo: %q %v", got, err)
	}
	if d.IDAtual() != 2 || len(d.IDs()) != 2 {
		t.Fatalf("a subchave herda o anel: atual=%d ids=%v", d.IDAtual(), d.IDs())
	}
	outro, _ := anel.Derivar("outro")
	if _, err := outro.Decifrar(cif, "ctx"); err == nil {
		t.Fatal("outro rótulo não abre")
	}
}

func TestConfiguracaoDoAnel(t *testing.T) {
	k1, k2 := b64(chaveAleatoria(t)), b64(chaveAleatoria(t))
	for nome, cfg := range map[string]Chaves{
		"id da atual repetido nas anteriores": {Atual: k2, AtualID: 1, Anteriores: "1=" + k1},
		"anterior sem id":                     {Atual: k2, AtualID: 2, Anteriores: k1},
		"anterior com id 0":                   {Atual: k2, AtualID: 2, Anteriores: "0=" + k1},
		"anterior curta":                      {Atual: k2, AtualID: 2, Anteriores: "1=curta"},
		"id repetido":                         {Atual: k2, AtualID: 3, Anteriores: "1=" + k1 + ",1=" + k1},
		"id da atual fora da faixa":           {Atual: k2, AtualID: 300},
	} {
		_, err := DaConfiguracaoAnel(cfg, true, "")
		if err == nil {
			t.Errorf("%s: deveria falhar", nome)
			continue
		}
		if strings.Contains(err.Error(), k1) || strings.Contains(err.Error(), k2) {
			t.Errorf("%s: o erro não pode conter a chave: %v", nome, err)
		}
	}
	c, err := DaConfiguracaoAnel(Chaves{Atual: k2, AtualID: 3, Anteriores: "1=" + k1 + "; 2=" + k1}, true, "")
	if err != nil || len(c.IDs()) != 3 || c.IDAtual() != 3 {
		t.Fatalf("três chaves: %v %v", c.IDs(), err)
	}
	if _, err := NovoAnel(0, map[byte][]byte{0: chaveAleatoria(t)}); err == nil {
		t.Fatal("o id 0 é inválido")
	}
	if _, err := DaConfiguracaoAnel(Chaves{}, true, ""); !errors.Is(err, ErrNaoConfigurado) {
		t.Fatalf("produção sem chave: %v", err)
	}
}

func TestAssinarPorSubchaveComJanelaDeCompatibilidade(t *testing.T) {
	antiga, nova := chaveAleatoria(t), chaveAleatoria(t)
	texto := "webhook|t|c|1"

	legadaAntes := hmacDe(antiga, texto) // o que o código antigo calculava: HMAC direto da chave

	semJanela := anelDeDuas(t, antiga, nova)
	if bytes.Equal(semJanela.Assinar(texto), legadaAntes) {
		t.Fatal("a assinatura nova não pode ser o HMAC direto da chave")
	}
	if semJanela.ConferirAssinatura(texto, legadaAntes) {
		t.Fatal("sem a janela, a assinatura antiga não vale")
	}
	if !semJanela.ConferirAssinatura(texto, semJanela.Assinar(texto)) {
		t.Fatal("a assinatura nova vale")
	}
	if semJanela.ConferirAssinatura("outro|texto", semJanela.Assinar(texto)) {
		t.Fatal("texto diferente não confere")
	}

	comJanela, err := DaConfiguracaoAnel(Chaves{Atual: b64(nova), AtualID: 2, Anteriores: "1=" + b64(antiga), AssinaturaLegada: true}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if !comJanela.ConferirAssinatura(texto, legadaAntes) {
		t.Fatal("na janela, a assinatura antiga vale")
	}
	// a assinatura feita antes da rotação, com a subchave da chave 1, continua valendo depois dela
	so1, _ := Novo(antiga)
	if !semJanela.ConferirAssinatura(texto, so1.Assinar(texto)) {
		t.Fatal("o endereço assinado com a chave 1 vale depois de entrar a chave 2")
	}
	// e a derivada herda a janela
	d, _ := comJanela.Derivar("r")
	if !d.legado {
		t.Fatal("a janela precisa passar para o cofre derivado")
	}
}

func TestRegistrarValidaEntradas(t *testing.T) {
	ctx := func(Linha) string { return "" }
	for nome, e := range map[string]Entrada{
		"tabela com SQL":    {Tabela: "x; DROP TABLE y", Coluna: "c", PK: []string{"id"}, Contexto: ctx},
		"sem chave":         {Tabela: "x", Coluna: "c", Contexto: ctx},
		"sem contexto":      {Tabela: "x", Coluna: "c", PK: []string{"id"}},
		"coluna extra ruim": {Tabela: "x", Coluna: "c", PK: []string{"id"}, Extras: []string{"a b"}, Contexto: ctx},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: deveria entrar em pânico", nome)
				}
			}()
			Registrar(e)
		}()
	}
}
