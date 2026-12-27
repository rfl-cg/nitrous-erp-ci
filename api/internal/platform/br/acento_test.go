package br

import (
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestSemAcento(t *testing.T) {
	casos := map[string]string{
		"":                     "",
		"Ação São João":        "Acao Sao Joao",
		"ÇÑÜÖÄ çñüöä":          "CNUOA cnuoa",
		"café ìïòùû ëî":        "cafe iiouu ei",
		"Crème brûlée à ténue": "Creme brulee a tenue",
		"sem acento 123 - ok":  "sem acento 123 - ok",
		"ÁÀÂÃÉÊÍÓÔÕÚ áàâãéêíóôõú": "AAAAEEIOOOU aaaaeeiooou",
	}
	for in, want := range casos {
		if got := SemAcento(in); got != want {
			t.Errorf("SemAcento(%q) = %q, queria %q", in, got, want)
		}
	}
}

// Normalize não pode mudar (as colunas `busca` já gravadas e o termo digitado têm que sair iguais): cada letra da tabela accents
// vira a mesma que SemAcento dá, e o que ela não cobre fica como estava.
func TestNormalizeIgualASemAcentoNasLetrasDaTabela(t *testing.T) {
	for de, para := range accents {
		if got := Normalize(string(de)); got != string(para) {
			t.Errorf("Normalize(%q) = %q, queria %q", de, got, string(para))
		}
		if got := SemAcento(string(de)); got != string(para) {
			t.Errorf("SemAcento(%q) = %q, queria %q", de, got, string(para))
		}
	}
	// fora da tabela: Normalize mantém (busca.Norm acrescenta o que o banco tira a mais), SemAcento tira.
	if got := Normalize("Lïà"); got != "lïa" {
		t.Errorf("Normalize mudou: %q", got)
	}
}

var acentoNaMao = regexp.MustCompile(`(?i)norm\.NF[CDK]+\b|unicode\.Mn\b|strings\.NewReplacer\(\s*"[áàâãäéèêëíìîïóòôõöúùûüçñ]"`)

// Exceções justificadas, com a contagem exata de usos por arquivo.
var acentoNaMaoPermitido = map[string]excecao{
	"atendimentoia/atendimento.go": {2, "filtro de segurança requer NFKC para ligaduras e letras largas e descarta marcas soltas antes da normalização de busca"},
	"platform/texto/latin1.go":     {1, "decompõe para converter o texto do SPED em ISO-8859-1 (latin1; DUP-110 moveu a função de sped.go para cá): precisa do NFD, não de texto sem acento"},
	"financeiro/cnab/registro.go":  {1, "dobra o texto para o ASCII maiúsculo que o banco aceita (º, ª e ° também): formato do arquivo CNAB"},
	"prospeccao/fachada.go":        {1, "só compõe (NFC) o texto da fachada; não tira acento"},
	"ibge/ibge.go":                 {1, "espelha a função SQL app_norm_texto da migration 0245 (mesma tabela); mantenha as duas iguais"},
}

// Guarda de arquitetura (DUP-20): ninguém tira acento na mão (norm.NFC/NFD/NFK*, unicode.Mn ou strings.NewReplacer("á", ...)) fora daqui; use
// br.SemAcento (ou br.Normalize para busca).
func TestNinguemTiraAcentoNaMao(t *testing.T) {
	guardaDeFontes(t, acentoNaMao, acentoNaMaoPermitido, "troque por br.SemAcento (ou br.Normalize)")
}

// ROB-115: NormalizeSep separa por tab, quebra de linha e espaços do Unicode; o Normalize segue descartando (chave gravada).
func TestNormalizeSepSeparaPorEspacoDoUnicode(t *testing.T) {
	for _, in := range []string{"PIX\tMERCADO", "PIX\r\nMERCADO", "PIX MERCADO", "PIX MERCADO", "  PIX   MERCADO "} {
		if got := NormalizeSep(in); got != "pix mercado" {
			t.Errorf("NormalizeSep(%q) = %q, queria %q", in, got, "pix mercado")
		}
	}
	if got := Normalize("PIX\tMERCADO"); got != "pixmercado" {
		t.Errorf("Normalize mudou: %q (alimenta busca e slug gravados)", got)
	}
}

// SemAcento é chamado por pedidos simultâneos (conversa, busca, arquivos): não pode dividir estado entre goroutines.
func TestSemAcentoConcorrente(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				n := i%7 + 1
				if j%50 == 0 {
					n = 1000 // passa dos 4 KB dos buffers da cadeia: a reaproveitada tem que voltar limpa
				}
				entrada := "Ação número " + strings.Repeat("çãéõ", n)
				esperado := "Acao numero " + strings.Repeat("caeo", n)
				if got := SemAcento(entrada); got != esperado {
					t.Errorf("SemAcento(%.40q…, n=%d) = %.40q…", entrada, n, got)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}
