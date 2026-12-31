package pix

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// Exemplo oficial do Manual do BR Code do Banco Central, seção 2.2 "Exemplo de um BR Code"
// (https://www.bcb.gov.br/content/estabilidadefinanceira/spb_docs/ManualBRCode.pdf, p. 12-13): 270 caracteres, CRC 0xAD38.
const exemploManual = "00020104141234567890123426580014BR.GOV.BCB.PIX0136123e4567-e12b-12d1-a456-426655440000" +
	"27300012BR.COM.OUTRO011001234567895204000053039865406123.455802BR5917NOME DO RECEBEDOR6008BRASILIA" +
	"61087007490062190515RP12345678-201980390012BR.COM.OUTRO01190123.ABCD.3456.WXYZ6304AD38"

func TestCRC16ExemploDoManual(t *testing.T) {
	if len(exemploManual) != 270 {
		t.Fatalf("o exemplo do manual tem 270 caracteres, a constante tem %d", len(exemploManual))
	}
	if got := CRC16(exemploManual[:len(exemploManual)-4]); got != 0xAD38 {
		t.Fatalf("CRC16 do exemplo do manual = %04X, esperado AD38", got)
	}
	c, err := Campos(exemploManual)
	if err != nil {
		t.Fatal(err)
	}
	if c["54"] != "123.45" || c["59"] != "NOME DO RECEBEDOR" || c["60"] != "BRASILIA" || c["58"] != "BR" || c["53"] != "986" {
		t.Fatalf("campos lidos do exemplo: %v", c)
	}
	// um caractere trocado quebra o CRC
	if _, err := Campos(strings.Replace(exemploManual, "123.45", "123.46", 1)); err == nil {
		t.Fatal("o CRC deveria falhar com o valor alterado")
	}
}

// Valor de verificação padrão do CRC-16/CCITT-FALSE (catálogo CRC RevEng): "123456789" → 0x29B1.
func TestCRC16ValorPadrao(t *testing.T) {
	if got := CRC16("123456789"); got != 0x29B1 {
		t.Fatalf("CRC16(\"123456789\") = %04X, esperado 29B1", got)
	}
}

func TestBRCodeEstatico(t *testing.T) {
	// mesma estrutura do manual (chave aleatória do exemplo, 58/59/60), no recorte do Pix estático: 00, 26, 52, 53, 54, 58, 59, 60, 62, 63
	got, err := BRCode(Cobranca{Chave: "123e4567-e12b-12d1-a456-426655440000", Valor: decimal.RequireFromString("123.45"), Nome: "Mercadão da Açaí Ltda", Cidade: "São Luís do Maranhão", TxID: "VENDA-42", Descricao: "Pedido 42"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Campos(got)
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if !strings.HasPrefix(got, "000201") || c["00"] != "01" || c["52"] != "0000" || c["53"] != "986" || c["54"] != "123.45" || c["58"] != "BR" {
		t.Fatalf("campos: %v", c)
	}
	if c["59"] != "Mercadao da Acai Ltda" || c["60"] != "Sao Luis do Mar" {
		t.Fatalf("nome/cidade sem acento e dentro do limite: %q %q", c["59"], c["60"])
	}
	if len(c["60"]) > 15 {
		t.Fatalf("cidade passou de 15: %q", c["60"])
	}
	conta := c["26"]
	if !strings.HasPrefix(conta, "0014br.gov.bcb.pix0136123e4567-e12b-12d1-a456-426655440000") || !strings.HasSuffix(conta, "0209Pedido 42") {
		t.Fatalf("campo 26: %q", conta)
	}
	if c["62"] != "0507VENDA42" {
		t.Fatalf("txid (só alfanumérico): %q", c["62"])
	}
	// a ordem dos campos é a do padrão
	ordem := []string{"000201", "26", "5204", "5303986", "5406", "5802BR", "59", "60", "62", "6304"}
	pos := -1
	for _, o := range ordem {
		i := strings.Index(got, o)
		if i <= pos {
			t.Fatalf("campo %s fora de ordem em %s", o, got)
		}
		pos = i
	}
}

func TestBRCodeSemValorETxidPadrao(t *testing.T) {
	got, err := BRCode(Cobranca{Chave: "+5511999998888", Nome: "Loja", Cidade: "Recife"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Campos(got)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c["54"]; ok {
		t.Fatal("sem valor não há campo 54")
	}
	if c["62"] != "0503***" {
		t.Fatalf("txid padrão: %q", c["62"])
	}
}

func TestBRCodeLimites(t *testing.T) {
	longa := strings.Repeat("ABCDEFGHIJ", 12)
	got, err := BRCode(Cobranca{Chave: "a@b.com", Valor: decimal.NewFromInt(1), Nome: longa, Cidade: longa, TxID: longa, Descricao: longa})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Campos(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(c["59"]) != 25 || len(c["60"]) != 15 || c["62"] != "0525"+longa[:25] || len(c["26"]) > 99 {
		t.Fatalf("limites: 59=%d 60=%d 62=%q 26=%d", len(c["59"]), len(c["60"]), c["62"], len(c["26"]))
	}
	for _, ruim := range []Cobranca{
		{Chave: "", Nome: "X", Cidade: "Y"},
		{Chave: "a@b.com", Nome: "", Cidade: "Y"},
		{Chave: "a@b.com", Nome: "X", Cidade: ""},
		{Chave: "a@b.com", Nome: "X", Cidade: "Y", Valor: decimal.NewFromInt(-1)},
	} {
		if _, err := BRCode(ruim); err == nil {
			t.Fatalf("deveria recusar %+v", ruim)
		}
	}
}

func TestNormalizarChave(t *testing.T) {
	casos := []struct {
		tipo, chave, esperado string
		ok                    bool
	}{
		{TipoCPF, "529.982.247-25", "52998224725", true},
		{TipoCPF, "111.111.111-11", "", false},
		{TipoCPF, "123", "", false},
		{TipoCNPJ, "42.407.426/0001-04", "42407426000104", true},
		{TipoCNPJ, "42.407.426/0001-05", "", false},
		{TipoCNPJ, "12.abc.345/01de-35", "12ABC34501DE35", true}, // CNPJ alfanumérico: maiúsculas, sem pontuação
		{TipoCNPJ, "12.ABC.345/01DE-36", "", false},
		{TipoCNPJ, "12.ABC.345/01DE-3A", "", false},
		{TipoEmail, " Fulano@Loja.COM.br ", "fulano@loja.com.br", true},
		{TipoEmail, "fulano@loja", "", false},
		{TipoEmail, "Fulano <fulano@loja.com>", "", false},
		{TipoEmail, "sem-arroba", "", false},
		{TipoTelefone, "(75) 99104-9960", "+5575991049960", true},
		{TipoTelefone, "+55 11 99999-8888", "+5511999998888", true},
		{TipoTelefone, "5511999998888", "+5511999998888", true},
		{TipoTelefone, "1199999888", "+551199999888", true},
		{TipoTelefone, "(75) 89104-9960", "", false}, // celular de 9 dígitos começa com 9
		{TipoTelefone, "(05) 99104-9960", "", false}, // DDD com zero
		{TipoTelefone, "9104-996", "", false},
		{TipoAleatoria, "123E4567-E89B-12D3-A456-426655440000", "123e4567-e89b-12d3-a456-426655440000", true},
		{TipoAleatoria, "123e4567e89b12d3a456426655440000", "123e4567-e89b-12d3-a456-426655440000", true},
		{TipoAleatoria, "123e4567-e89b-12d3-a456", "", false},
		{"", "52998224725", "", false},
		{TipoCPF, "", "", false},
	}
	for _, c := range casos {
		got, ok := NormalizarChave(c.tipo, c.chave)
		if ok != c.ok || (ok && got != c.esperado) {
			t.Errorf("NormalizarChave(%q, %q) = %q, %v; esperado %q, %v", c.tipo, c.chave, got, ok, c.esperado, c.ok)
		}
	}
}

func TestMascararChave(t *testing.T) {
	casos := map[[2]string]string{
		{TipoCPF, "52998224725"}:                                "***.982.247-**",
		{TipoCNPJ, "42407426000104"}:                            "**.407.426/****-**",
		{TipoEmail, "fulano@loja.com"}:                          "f***@loja.com",
		{TipoEmail, "élida@nitrous.test"}:                       "é***@nitrous.test",
		{TipoEmail, "@nitrous.test"}:                            "***", // DUP-72: sem parte local (nunca gravada) vira o «***» da auditoria; antes «***@nitrous.test»
		{TipoTelefone, "+5575991049960"}:                        "**********9960",
		{TipoAleatoria, "123e4567-e89b-12d3-a456-426655440000"}: "123e…0000",
		{TipoCPF, ""}:                                           "",
	}
	for in, want := range casos {
		if got := MascararChave(in[0], in[1]); got != want {
			t.Errorf("MascararChave(%v) = %q, esperado %q", in, got, want)
		}
	}
}

// mascararAntigo é o ramo de e-mail de MascararChave antes do DUP-72 (strings.Cut no 1.º «@» + 1.ª runa), guardado
// para provar que a troca por texto.MascararEmailASCII não muda nada nas chaves que NormalizarChave aceita.
func mascararAntigo(chave string) string {
	a, dom, _ := strings.Cut(chave, "@")
	_, tam := utf8.DecodeRuneInString(a)
	return a[:tam] + "***@" + dom
}

func TestMascararChaveEmailIgualCopiaAntiga(t *testing.T) {
	aceitas := 0
	for _, in := range []string{
		"fulano@loja.com", "Fulano@Loja.COM", "élida@nitrous.test", "joão.ção@nitrous.test", "a@b.co",
		"ana+pix@nitrous.test", "ana+pix+2@sub.dominio.nitrous.test", "x@mail.sub.nitrous.test", "😀ana@nitrous.test",
		"o'neil@nitrous.test", "a_b-c.d@nitrous.test", strings.Repeat("a", 64) + "@nitrous.test",
		// recusadas por NormalizarChave: nunca chegam à máscara gravada
		"semarroba", "@nitrous.test", "a@b@nitrous.test", `"a@b"@nitrous.test`, "Ana <ana@nitrous.test>", "ana@semponto",
	} {
		chave, ok := NormalizarChave(TipoEmail, in)
		if !ok {
			continue
		}
		aceitas++
		if got, want := MascararChave(TipoEmail, chave), mascararAntigo(chave); got != want {
			t.Errorf("%q: %q != %q (antiga)", chave, got, want)
		}
	}
	if aceitas < 12 {
		t.Fatalf("só %d chaves aceitas: a tabela perdeu casos válidos", aceitas)
	}
	// os três casos de borda que mudam (PENDENCIAS.md, DUP-72): nenhum passa por NormalizarChave
	for in, c := range map[string][2]string{
		"semarroba":        {"s***@", "***"},
		"@nitrous.test":    {"***@nitrous.test", "***"},
		"a@b@nitrous.test": {"a***@b@nitrous.test", "a***@nitrous.test"},
	} {
		if _, ok := NormalizarChave(TipoEmail, in); ok {
			t.Errorf("%q deveria ser recusada por NormalizarChave", in)
		}
		if antes, depois := mascararAntigo(in), MascararChave(TipoEmail, in); antes != c[0] || depois != c[1] {
			t.Errorf("%q: antes %q, depois %q; esperado %q e %q", in, antes, depois, c[0], c[1])
		}
	}
}

func TestASCII(t *testing.T) {
	if got := ASCII("  AÇAÍ  São João—Ltda\t"); got != "ACAI Sao JoaoLtda" {
		t.Fatalf("ASCII: %q", got)
	}
}

// Chave de e-mail com 77 caracteres (o máximo) ocupa o campo 26 inteiro: a descrição some em vez de dar pânico.
func TestBRCodeChaveLongaComDescricao(t *testing.T) {
	for _, tam := range []int{70, 74, 75, 76, 77} {
		chave := strings.Repeat("a", tam-len("@nitrous.test")) + "@nitrous.test"
		got, err := BRCode(Cobranca{Chave: chave, Valor: decimal.RequireFromString("10"), Nome: "Loja", Cidade: "Recife", Descricao: "Conta 1234 de teste"})
		if err != nil {
			t.Fatalf("chave de %d: %v", tam, err)
		}
		c, err := Campos(got)
		if err != nil {
			t.Fatalf("chave de %d: %v", tam, err)
		}
		if len(c["26"]) > 99 || !strings.Contains(c["26"], chave) {
			t.Fatalf("chave de %d: campo 26 = %q", tam, c["26"])
		}
	}
	if cortar("abc", 0) != "" || cortar("abc", -4) != "" {
		t.Fatal("cortar com tamanho <= 0 deve devolver vazio")
	}
}

func TestBRCodeChaveCNPJAlfanumerica(t *testing.T) {
	chave, ok := NormalizarChave(TipoCNPJ, "12.ABC.345/01DE-35")
	if !ok || chave != "12ABC34501DE35" {
		t.Fatalf("chave: %q %v", chave, ok)
	}
	got, err := BRCode(Cobranca{Chave: chave, Valor: decimal.RequireFromString("10.00"), Nome: "Loja Teste", Cidade: "Feira de Santana", TxID: "V1"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Campos(got)
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if !strings.Contains(c["26"], "011412ABC34501DE35") {
		t.Fatalf("campo 26 sem a chave alfanumérica: %q", c["26"])
	}
	if m := MascararChave(TipoCNPJ, chave); m != "**.ABC.345/****-**" {
		t.Fatalf("máscara: %q", m)
	}
}

func TestChaveCNPJRecusaCaracteresProibidos(t *testing.T) {
	for _, sufixo := range []string{"!", "\u00e9", "\x00", "\t", "\n"} {
		if _, ok := NormalizarChave(TipoCNPJ, "12ABC34501DE35"+sufixo); ok {
			t.Errorf("aceitou sufixo %q", sufixo)
		}
	}
}
