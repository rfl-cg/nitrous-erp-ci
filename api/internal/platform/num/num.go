// Package num reúne a leitura de números, datas e textos opcionais dos formulários
// (Estoque, Vendas…), com as mensagens de erro por campo já em português.
package num

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

var reNum = regexp.MustCompile(`^-?\d{1,12}(\.\d{1,4})?$`)

// Dec converte texto em decimal aceitando vírgula ("1.234,56" ou "1234.56"). Vazio = zero.
func Dec(f apperr.Fields, campo, s string) decimal.Decimal {
	return lerDecimal(f, campo, s, reNum)
}

// Normalizar põe o texto no formato de ponto decimal (para quem guarda o texto e valida com regex própria): com vírgula, os
// pontos da parte inteira são milhar e só valem se estão em grupos de três («1.234,56» → «1234.56»); sem vírgula, o ponto já é
// decimal («1234.56»). O que não é formato brasileiro volta como veio, com a vírgula, e nenhum leitor o aceita: ponto depois da
// vírgula («1,234.56», milhar em vírgula do inglês), milhar fora de lugar («1.2,3», «12.5,5», «000.,5»). Antes, esses viravam
// um valor errado (DUP-121).
func Normalizar(s string) string {
	s = strings.TrimSpace(s)
	i := strings.Index(s, ",")
	if i < 0 {
		return s
	}
	inteira := s[:i]
	if strings.Contains(s[i:], ".") || strings.Contains(inteira, ".") && !reMilhar.MatchString(inteira) {
		return s
	}
	return strings.ReplaceAll(inteira, ".", "") + "." + strings.ReplaceAll(s[i+1:], ",", ".")
}

// reMilhar é a parte inteira com os pontos de milhar bem postos: grupos de três depois do primeiro de um a três dígitos.
var reMilhar = regexp.MustCompile(`^[+-]?\d{1,3}(\.\d{3})+$`)

// reTexto é o formato aceito por Texto: sinal opcional, dígitos e ponto decimal (sem expoente, sem «inf»/«nan»).
var reTexto = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)$`)

// TextoOuZero é Texto para quem lê o texto já validado e quer zero no que não é número (DUP-121b): o cálculo fiscal lê o
// mesmo texto, do mesmo jeito, que o validador do cadastro aceitou. Não serve a dado de outro sistema (XML, JSON, banco),
// que fica com DecOuZero.
func TextoOuZero(s string) decimal.Decimal {
	d, _ := Texto(s)
	return d
}

// Texto lê um número solto («1.234,56», «1234.56», «19,9») sem registrar erro de campo: serve a leitores de texto
// livre (IA, voz, planilha, migração), onde o valor inválido é descartado em vez de virar mensagem. Mesma
// normalização de Dec, sem o limite de casas; ok=false para vazio ou fora do formato. Nunca passa por float64.
func Texto(s string) (decimal.Decimal, bool) {
	s = Normalizar(s)
	if s == "" || len(s) > 30 || !reTexto.MatchString(s) {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

// NormalizarMisto põe no formato de ponto decimal um texto que pode vir em português OU em inglês na mesma coluna
// (extrato OFX, relatório do Mercado Pago): **o último separador decide**. «1.234,56» (vírgula por último), «1,234.56»
// (ponto por último) e «1234.56» dão «1234.56». Quem tem só um separador não tem milhar: «1.234» e «1,234» sozinhos são
// **decimais** (1,234), não milhar — é o que o OFX e o Mercado Pago sempre fizeram (DUP-248, sem mudança de valor). Quem
// precisa de «1.234» = 1234 (milhar brasileiro) usa Normalizar/Texto
// (formulário) ou DaPlanilha (célula de planilha). Só apara espaços nas pontas: não confere o formato (isso é do NewFromString,
// em TextoMisto).
func NormalizarMisto(s string) string {
	s = strings.TrimSpace(s)
	ponto, virg := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case virg > ponto: // 1.234,56
		return strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	case ponto >= 0 && virg >= 0: // 1,234.56
		return strings.ReplaceAll(s, ",", "")
	}
	return s
}

// TextoMisto lê o número de NormalizarMisto como decimal; ok=false para vazio ou o que o decimal.NewFromString recusa.
// Não limita o tamanho nem recusa notação científica («1e3» = 1000), como os dois leitores que ele substituiu: quem lê arquivo
// de terceiros limita o texto antes da chamada (o OFX corta em 40 caracteres, porque NewFromString é quadrático).
func TextoMisto(s string) (decimal.Decimal, bool) {
	s = NormalizarMisto(s)
	if s == "" {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

// DeJSON lê um valor vindo de JSON decodificado (float64, json.Number ou texto) como decimal, sem notação científica
// no texto intermediário (um float64 de 0,00001 vira «0.00001», não «1e-05»).
func DeJSON(v any) (decimal.Decimal, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return decimal.Zero, false
		}
		d, err := decimal.NewFromString(strconv.FormatFloat(x, 'f', -1, 64))
		return d, err == nil
	case json.Number:
		return Texto(string(x))
	case string:
		return Texto(x)
	}
	return decimal.Zero, false
}

// JSONNumber devolve o decimal como número JSON (sem aspas e sem passar por float64).
func JSONNumber(d decimal.Decimal) json.Number { return json.Number(d.String()) }

func lerDecimal(f apperr.Fields, campo, s string, re *regexp.Regexp) decimal.Decimal {
	s = Normalizar(s)
	if s == "" {
		return decimal.Zero
	}
	if !re.MatchString(s) {
		f.Add(campo, "Número inválido.")
		return decimal.Zero
	}
	d, _ := decimal.NewFromString(s)
	return d
}

// S2 formata com duas casas (valores em reais).
func S2(d decimal.Decimal) string { return d.StringFixed(2) }

// Moeda lê valores em reais sem permitir frações de centavo antes das somas e validações.
func Moeda(f apperr.Fields, campo, s string) decimal.Decimal {
	d := Dec(f, campo, s)
	if d.Exponent() < -2 {
		f.Add(campo, "Informe um valor monetário com no máximo 2 casas decimais.")
	}
	return d
}

// Nz devolve nil para texto vazio (coluna NULL), aparando antes: "  " também vira nil.
func Nz(s string) *string { return texto.Nulo(strings.TrimSpace(s)) }

// Data lê AAAA-MM-DD.
func Data(f apperr.Fields, campo, s string, obrigatoria bool) *time.Time {
	return DataMsg(f, campo, s, obrigatoria, br.MsgDataInvalida)
}

// DataMsg mantém a mensagem de formato específica do formulário.
func DataMsg(f apperr.Fields, campo, s string, obrigatoria bool, msg string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		if obrigatoria {
			f.Add(campo, "Informe a data.")
		}
		return nil
	}
	t, ok := br.ParseDataMsg(f, campo, s, msg)
	if !ok {
		return nil
	}
	return &t
}

// layoutsDataHora são os formatos de data e hora aceitos nos formulários fiscais, na ordem em que são tentados.
var layoutsDataHora = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"}

// DataHora lê data e hora digitadas (RFC 3339, «AAAA-MM-DDTHH:MM:SS», «…THH:MM», «AAAA-MM-DD HH:MM» ou «AAAA-MM-DD»), no
// fuso de Brasília quando o texto não traz o próprio. Vazio devolve o padrão sem erro; texto inválido acrescenta «Data
// inválida (use AAAA-MM-DDTHH:MM).» ao campo e devolve o padrão (DUP-155).
func DataHora(f apperr.Fields, campo, s string, padrao time.Time) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return padrao
	}
	for _, layout := range layoutsDataHora {
		if t, err := time.ParseInLocation(layout, s, br.Local()); err == nil {
			return t
		}
	}
	f.Add(campo, "Data inválida (use AAAA-MM-DDTHH:MM).")
	return padrao
}

// DecCampo lê um número digitado (por Texto: «1.234,56» e «1234.56»). Vazio é zero; o que não é número acrescenta «Número
// inválido.» e devolve zero; negativo acrescenta «Não pode ser negativo.» e devolve o valor, a menos que negativo seja true
// (DUP-155).
func DecCampo(f apperr.Fields, campo, s string, negativo bool) decimal.Decimal {
	if strings.TrimSpace(s) == "" {
		return decimal.Zero
	}
	d, ok := Texto(s)
	if !ok {
		f.Add(campo, "Número inválido.")
		return decimal.Zero
	}
	if d.IsNegative() && !negativo {
		f.Add(campo, "Não pode ser negativo.")
	}
	return d
}

// DStr formata uma data opcional como AAAA-MM-DD.
func DStr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// Str devolve o texto de um ponteiro (vazio quando nil).
func Str(s *string) string { return Val(s) }

// Val devolve o valor do ponteiro, ou o valor zero do tipo quando é nil (DUP-129).
func Val[T any](p *T) T {
	var zero T
	return ValOu(p, zero)
}

// ValOu devolve o valor do ponteiro, ou o padrão quando é nil.
func ValOu[T any](p *T, padrao T) T {
	if p == nil {
		return padrao
	}
	return *p
}

// Ptr devolve o ponteiro de uma cópia do valor (para campos opcionais de structs e de SDKs).
func Ptr[T any](v T) *T { return &v }

// IgualPtr diz se dois ponteiros opcionais têm o mesmo valor: dois nil são iguais; um nil e um valor, diferentes.
func IgualPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// UUIDOuNil devolve nil para o UUID zerado (coluna NULL) e um ponteiro para id nos demais casos.
func UUIDOuNil(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// TempoOuNil devolve nil para a data zerada (coluna NULL) e um ponteiro para a data nos demais casos, como UUIDOuNil.
func TempoOuNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// DecOuZero lê texto como decimal sem reclamar: apara espaços, aceita vírgula como separador decimal quando o texto
// não tem ponto («1,5» = 1.5) e devolve zero para vazio ou lixo. É para dados que já vêm de outro sistema (XML, JSON,
// banco); formulário do usuário usa Dec/Moeda, que recusam número ruim com mensagem por campo.
// «1,234» vira 1.234 (a vírgula é lida como decimal, como nas cópias antigas com vírgula).
// «1.234,56» (ponto e vírgula juntos) é lixo aqui e vira zero, como nas cópias antigas; quem precisa dele usa Dec.
func DecOuZero(s string) decimal.Decimal {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, ".") {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return DecEstritoOuZero(s)
}

// DecEstritoOuZero preserva o formato de decimal.NewFromString, sem aparar nem converter vírgulas.
func DecEstritoOuZero(s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

// Unicos devolve os itens sem repetição, na ordem da primeira aparição. Nunca devolve nil (lista vazia, não NULL).
func Unicos[T comparable](itens []T) []T {
	out := make([]T, 0, len(itens))
	vistos := make(map[T]struct{}, len(itens))
	for _, it := range itens {
		if _, ok := vistos[it]; !ok {
			vistos[it] = struct{}{}
			out = append(out, it)
		}
	}
	return out
}

// PositivoOuNil representa valores não positivos como NULL no banco.
func PositivoOuNil(d decimal.Decimal) *decimal.Decimal {
	if d.IsPositive() {
		return &d
	}
	return nil
}

// MapaOuVazio garante que o JSON de campos extras seja um objeto, mesmo sem campos.
func MapaOuVazio(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// IDs conserva a ordem e as repetições. A lista vazia vira um array SQL vazio, nunca NULL.
func IDs[T any](itens []T, id func(T) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(itens))
	for i, item := range itens {
		out[i] = id(item)
	}
	return out
}

// DataOuNil lê AAAA-MM-DD sem produzir erro de formulário.
func DataOuNil(s string) *time.Time {
	t, ok := br.DataISO(strings.TrimSpace(s))
	if !ok {
		return nil
	}
	return &t
}

// DiaCivilOuNil preserva a data da origem, sem converter o fuso.
func DiaCivilOuNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return Ptr(br.DiaCivil(t))
}
