package br

import (
	"regexp"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	casos := map[string]string{
		"":                       "",
		"   ":                    "",
		"Bebidas":                "bebidas",
		"Ação São João":          "acao-sao-joao",
		"  Café   com   Leite  ": "cafe-com-leite",
		"Óleo & Gás (50%)":       "oleo-gas-50",
		"---A--B---":             "a-b",
		"R$ 10,00 / un.":         "r-10-00-un",
		"😀😀":                     "",
		"@#$%":                   "",
		"Pão 😀 doce":             "pao-doce",
		"ÇÑÜÖÄ":                  "cnuoa",
	}
	for in, want := range casos {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, queria %q", in, got, want)
		}
	}
}

// Cópias das duas implementações que o Slug substituiu (itens.slugify e o nome do arquivo de relatorios/personalizados.go).
var reSlugAntigo = regexp.MustCompile(`[^a-z0-9]+`)

func slugifyAntigo(s string) string {
	return strings.Trim(reSlugAntigo.ReplaceAllString(Normalize(s), "-"), "-")
}

func slugRelatorioAntigo(nome string) string {
	slug := strings.Trim(reSlugAntigo.ReplaceAllString(strings.ToLower(SemAcento(nome)), "-"), "-")
	if slug == "" {
		slug = "relatorio"
	}
	return slug
}

func nomesBaseSlug() []string {
	return []string{
		"", " ", "   ", "-", "---", "_", "a", "A", "Z9", "0", "123", "12 34",
		"Bebidas", "BEBIDAS", "Bebidas Geladas", "Bebidas  Geladas", "  Bebidas\tGeladas\n", "Bebidas-Geladas", "Bebidas_Geladas",
		"Ação", "São João", "Pão de Queijo", "Açaí", "Café", "Crème brûlée", "Jalapeño", "Über", "naïve", "Ærø", "Ångström",
		"ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑ", "áàâãäéèêëíìîïóòôõöúùûüçñ",
		"Łódź", "ł", "Ł", "ø", "Ø", "ß", "Straße", "œ", "Œuvre", "æ", "đ", "Đ", "ð", "þ", "ı", "İstanbul", "ŋ",
		"ç", "Ç", "ÇÇ", "çedilha",
		"😀", "😀😀", "Pão 😀 doce", "👨\u200d👩\u200d👧 Família", "🇧🇷 Brasil", "❤️", "★", "☆☆☆",
		"@#$%", "!!!", "...", "R$ 10,00", "R$ 10,00 / un.", "50%", "Óleo & Gás (50%)", "a/b\\c", "a+b=c", "[x]", "{y}", "<z>",
		"a.b.c", "a,b;c", "a'b\"c", "tab\tsep", "nova\nlinha", "cr\rlf", "nbsp aqui", "fim\u200bzero", "zw\u200djoin", "sh\u00ady", "ctrl\x01x", "del\x7fx",
		"ａｂｃ", "１２３", "Ⅳ", "①", "²", "½", "µ", "™", "©", "®", "€", "£", "¥",
		"日本語", "中文", "한국어", "русский", "Ελληνικά", "עברית", "العربية", "हिन्दी",
		"Mix 日本 e Pão", "ñandú", "é", "à", "Å", "́", "x́y",
		"Produtos Gerais", "Material de Construção", "Ferragens & Ferramentas", "Higiene e Limpeza", "Informática / Acessórios",
		"Eletrônicos", "Bebê", "Móveis", "Pneus 195/55 R15", "Tinta 18L", "Cabo 2,5mm²", "Lâmpada LED 9W", "Vinho Tinto 750ml",
		"Água Mineral", "Açúcar Refinado", "Feijão Preto", "Ovos Caipira", "Hortifrúti", "Frios & Laticínios", "Pães e Bolos",
		"Relatório de Vendas", "Vendas por Vendedor - Dezembro/2026", "Contas a Receber (Vencidas)", "DRE 2026", "Estoque mínimo", "Curva ABC",
		"Fluxo de Caixa: Anual", "Clientes *VIP*", "Comissão? Sim!", "Margem #1", "Top 10 — Produtos", "Top 10 – Produtos", "«Aspas»", "“curvas”",
	}
}

func nomesSlug() []string {
	base := nomesBaseSlug()
	var out []string
	out = append(out, base...)
	// repetições e espaços repetidos / pontas
	for _, b := range base {
		out = append(out, "  "+b+"  ", b+" "+b, b+"---", "-"+b)
	}
	return out
}

func TestSlugEquivaleAoSlugifyDoItens(t *testing.T) {
	nomes := nomesSlug()
	if len(nomes) < 200 {
		t.Fatalf("poucos nomes (%d); a prova pede ~200", len(nomes))
	}
	for _, n := range nomes {
		if got, want := Slug(n), slugifyAntigo(n); got != want {
			t.Errorf("Slug(%q) = %q, itens.slugify dava %q (slug gravado dos grupos mudaria)", n, got, want)
		}
	}
}

// SlugArquivo tem que dar o mesmo nome de arquivo que o relatório personalizado dava (regra 11: nada muda para quem exporta).
func TestSlugArquivoIgualAoDoRelatorioAntigo(t *testing.T) {
	nomes := nomesSlug()
	if len(nomes) < 200 {
		t.Fatalf("poucos nomes (%d); a prova pede ~200", len(nomes))
	}
	for _, n := range nomes {
		want := slugRelatorioAntigo(n)
		got := SlugArquivo(n)
		if got == "" {
			got = "relatorio"
		}
		if got != want {
			t.Errorf("SlugArquivo(%q) = %q, o relatório dava %q", n, got, want)
		}
	}
	for in, want := range map[string]string{"Crème brûlée": "creme-brulee", "naïve": "naive", "tab\tsep": "tab-sep", "Relatório de Vendas": "relatorio-de-vendas"} {
		if got := SlugArquivo(in); got != want {
			t.Errorf("SlugArquivo(%q) = %q, queria %q", in, got, want)
		}
	}
}
