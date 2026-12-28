package rotas

import (
	"bytes"
	"encoding/base64"
	"testing"
)

// TEST-121: o texto do endereço que vai ao serviço de mapas e a foto da fachada do check-in.

func TestTextoEndereco(t *testing.T) {
	casos := []struct {
		nome                       string
		logr, num, bairro, cid, uf string
		quer                       string // vazio = não há o que procurar
	}{
		{"completo", "Rua das Flores", "123", "Centro", "Campinas", "SP", "Rua das Flores, 123, Centro, Campinas, SP, Brasil"},
		{"sem logradouro", "", "123", "Centro", "Campinas", "SP", ""},
		{"logradouro só com espaços", "   ", "123", "Centro", "Campinas", "SP", ""},
		{"sem cidade", "Rua das Flores", "123", "Centro", "", "SP", ""},
		{"cidade só com espaços", "Rua das Flores", "123", "Centro", "  ", "SP", ""},
		{"s/n minúsculo", "Rua das Flores", "s/n", "Centro", "Campinas", "SP", "Rua das Flores, Centro, Campinas, SP, Brasil"},
		{"S/N maiúsculo", "Rua das Flores", "S/N", "Centro", "Campinas", "SP", "Rua das Flores, Centro, Campinas, SP, Brasil"},
		{"S/n misto com espaços", "Rua das Flores", " S/n ", "Centro", "Campinas", "SP", "Rua das Flores, Centro, Campinas, SP, Brasil"},
		{"«sn» sem barra é número", "Rua das Flores", "sn", "Centro", "Campinas", "SP", "Rua das Flores, sn, Centro, Campinas, SP, Brasil"},
		{"número vazio", "Rua das Flores", "", "Centro", "Campinas", "SP", "Rua das Flores, Centro, Campinas, SP, Brasil"},
		{"número só com espaços", "Rua das Flores", "  ", "Centro", "Campinas", "SP", "Rua das Flores, Centro, Campinas, SP, Brasil"},
		{"sem bairro", "Rua das Flores", "123", "", "Campinas", "SP", "Rua das Flores, 123, Campinas, SP, Brasil"},
		{"UF vazia", "Rua das Flores", "123", "Centro", "Campinas", "", "Rua das Flores, 123, Centro, Campinas, Brasil"},
		{"UF só com espaços", "Rua das Flores", "123", "Centro", "Campinas", "  ", "Rua das Flores, 123, Centro, Campinas, Brasil"},
		{"mínimo: logradouro e cidade", "Rua das Flores", "", "", "Campinas", "", "Rua das Flores, Campinas, Brasil"},
		{"espaços em todos os campos", "  Rua das Flores ", " 123 ", " Centro ", " Campinas ", " SP ", "Rua das Flores, 123, Centro, Campinas, SP, Brasil"},
	}
	for _, c := range casos {
		got, ok := TextoEndereco(c.logr, c.num, c.bairro, c.cid, c.uf)
		if c.quer == "" {
			if ok || got != "" {
				t.Errorf("%s: TextoEndereco = %q, %v; quer vazio e falso", c.nome, got, ok)
			}
			continue
		}
		if !ok || got != c.quer {
			t.Errorf("%s: TextoEndereco = %q, %v; quer %q, true", c.nome, got, ok, c.quer)
		}
	}
}

// fotoTeste é um JPEG de mentira: os 3 bytes do cabeçalho e lixo até o tamanho pedido (nada de imagem real).
func fotoTeste(n int) []byte {
	b := bytes.Repeat([]byte{0x5a}, n)
	copy(b, jpegMagic)
	return b
}

func dataURLJPEG(b []byte) string { return prefixoJPEG + base64.StdEncoding.EncodeToString(b) }

func TestDecodificarFotoFachada(t *testing.T) {
	const (
		naoJPEG  = "A foto deve ser um JPEG (data URL)."
		grande   = "A foto é grande demais (até 400 KB)."
		invalida = "A imagem não é um JPEG válido."
	)
	png := append([]byte{0x89, 'P', 'N', 'G'}, bytes.Repeat([]byte{1}, 20)...)
	casos := []struct {
		nome string
		foto string
		erro string // vazio = aceita
		tam  int    // bytes decodificados quando aceita
	}{
		{"vazia: sem foto, sem erro", "", "", 0},
		{"só o cabeçalho do JPEG", dataURLJPEG(jpegMagic), "", 3},
		{"JPEG pequeno", dataURLJPEG(fotoTeste(1000)), "", 1000},
		{"no limite de 400 KB", dataURLJPEG(fotoTeste(maxFotoBytes)), "", maxFotoBytes},
		{"1 byte acima do limite (passa o corte do texto, cai no do tamanho)", dataURLJPEG(fotoTeste(maxFotoBytes + 1)), grande, 0},
		{"muito acima do limite (corte do texto)", dataURLJPEG(fotoTeste(maxFotoBytes + 3)), grande, 0},
		{"sem o prefixo", base64.StdEncoding.EncodeToString(fotoTeste(10)), naoJPEG, 0},
		{"prefixo de PNG", "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), naoJPEG, 0},
		{"prefixo em maiúsculas", "DATA:IMAGE/JPEG;BASE64," + base64.StdEncoding.EncodeToString(fotoTeste(10)), naoJPEG, 0},
		{"prefixo sem o base64", "data:image/jpeg,abc", naoJPEG, 0},
		{"base64 inválido", prefixoJPEG + "isto não é base64!!", invalida, 0},
		{"base64 sem preenchimento", prefixoJPEG + base64.RawStdEncoding.EncodeToString(fotoTeste(10)), invalida, 0},
		{"depois do prefixo, nada", prefixoJPEG, invalida, 0},
		{"sem a assinatura JPEG (é PNG)", dataURLJPEG(png), invalida, 0},
		{"assinatura incompleta", dataURLJPEG([]byte{0xff, 0xd8}), invalida, 0},
		{"assinatura em outro lugar", dataURLJPEG(append([]byte{0}, fotoTeste(10)...)), invalida, 0},
	}
	for _, c := range casos {
		b, msg := DecodificarFotoFachada(c.foto)
		if msg != c.erro {
			t.Errorf("%s: mensagem = %q, quer %q", c.nome, msg, c.erro)
		}
		if c.erro != "" {
			if b != nil {
				t.Errorf("%s: devolveu %d bytes junto do erro", c.nome, len(b))
			}
			continue
		}
		if len(b) != c.tam {
			t.Errorf("%s: %d bytes, quer %d", c.nome, len(b), c.tam)
		}
		if c.tam > 0 && !bytes.HasPrefix(b, jpegMagic) {
			t.Errorf("%s: os bytes devolvidos perderam a assinatura", c.nome)
		}
	}
}
