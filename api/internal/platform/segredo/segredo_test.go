package segredo

import (
	"bytes"
	"strings"
	"testing"
)

func TestCifrarDecifrar(t *testing.T) {
	c, err := DaConfiguracao("", false, "teste")
	if err != nil {
		t.Fatal(err)
	}
	texto := []byte("senha-do-certificado")
	cif, err := c.Cifrar(texto, "tenant/loja")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(cif, texto) {
		t.Fatal("o texto puro apareceu no conteúdo cifrado")
	}
	cif2, _ := c.Cifrar(texto, "tenant/loja")
	if bytes.Equal(cif, cif2) {
		t.Fatal("o nonce deveria mudar a cada cifra")
	}
	got, err := c.Decifrar(cif, "tenant/loja")
	if err != nil || !bytes.Equal(got, texto) {
		t.Fatalf("decifrar: %q %v", got, err)
	}
	if _, err := c.Decifrar(cif, "outra/loja"); err == nil {
		t.Fatal("o contexto errado não pode abrir")
	}
	cif[len(cif)-1] ^= 1
	if _, err := c.Decifrar(cif, "tenant/loja"); err == nil {
		t.Fatal("conteúdo adulterado não pode abrir")
	}
}

func TestProducaoExigeChave(t *testing.T) {
	if _, err := DaConfiguracao("", true, "x"); err != ErrNaoConfigurado {
		t.Fatalf("esperava ErrNaoConfigurado, veio %v", err)
	}
	if _, err := DaConfiguracao("curta", true, "x"); err == nil {
		t.Fatal("chave inválida deveria falhar")
	}
	chave := strings.Repeat("A", 43) + "="
	if _, err := DaConfiguracao(chave, true, "x"); err != nil {
		t.Fatal(err)
	}
	var nulo *Cofre
	if _, err := nulo.Cifrar([]byte("x"), ""); err != ErrNaoConfigurado {
		t.Fatal("cofre nulo deveria falhar")
	}
}

func TestDerivarSeparaOsUsos(t *testing.T) {
	mestre, err := Novo(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := mestre.Derivar("nitrous-2fa")
	b, _ := mestre.Derivar("outro")
	cifrado, err := a.Cifrar([]byte("segredo"), "ctx")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.Decifrar(cifrado, "ctx"); err != nil || string(got) != "segredo" {
		t.Fatalf("a mesma subchave abre: %q %v", got, err)
	}
	if _, err := b.Decifrar(cifrado, "ctx"); err == nil {
		t.Fatal("outra subchave não pode abrir")
	}
	if _, err := mestre.Decifrar(cifrado, "ctx"); err == nil {
		t.Fatal("a chave mestra não abre o que é da subchave")
	}
	if _, err := (*Cofre)(nil).Derivar("x"); err == nil {
		t.Fatal("cofre nulo deve falhar")
	}
}

func TestSensivel(t *testing.T) {
	for _, n := range []string{"senha", "u.senha_hash", "password", "api_key", "ApiKey", "token", "refresh_token", "certificado_pfx", "csc", "id_csc", "codigo_gerente_hash",
		"usuario_2fa", "segredo_totp", "client_secret", "chaves_api", "credenciais", "cifrado", "app_key", "key", "x.api.key", "certificate", "encrypted_blob", "cipher_text", "hmac_sig", "auth_code", "authorization", "assinada", "signature", "cvv", "cartao_numero", "access_key"} {
		if !Sensivel(n) {
			t.Errorf("%q devia ser sensível", n)
		}
	}
	for _, n := range []string{"descricao", "p.nome", "chave", "chave de acesso", "numero_venda", "emissao", "hashtag_nao", "pinheiro", "valor_unit", "Observações internas", "protocolo", "documento", "autorizada em", "monkeyboard", "keyboard"} {
		if Sensivel(n) {
			t.Errorf("%q não devia ser sensível", n)
		}
	}
}
