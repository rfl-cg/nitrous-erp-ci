package cadastros

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// Peças do motor de campos extras usadas por mais de um módulo (clientes, oportunidades e prospecção do CRM): filtro pelo índice GIN do
// jsonb, texto para exportação e a resposta sim/não. A definição continua na tabela campos_extras (CRM-G15).

// reNumeroFiltro: número do filtro de campo extra (ponto decimal, sem expoente); vai ao jsonb como json.Number, sem passar por float64.
var reNumeroFiltro = regexp.MustCompile(`^-?\d{1,15}(\.\d{1,6})?$`)

// reSeparaPar acha onde começa o próximo «id:valor» quando vários vêm num texto só. A vírgula do valor («1,5», «Silva, Filho»)
// não separa nada: por isso o corte pede o id de um campo depois dela.
var reSeparaPar = regexp.MustCompile(`,\s*[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}:`)

// separarPares devolve um «id:valor» por item, venham os filtros repetidos (campo=a&campo=b) ou juntos por vírgula (campo=a,b).
func separarPares(pares []string) []string {
	out := make([]string, 0, len(pares))
	for _, p := range pares {
		ini := 0
		for _, corte := range reSeparaPar.FindAllStringIndex(p, -1) {
			out = append(out, p[ini:corte[0]])
			ini = corte[0] + 1
		}
		out = append(out, p[ini:])
	}
	return out
}

// numeroDigitado lê o número digitado num filtro de campo extra, em português: «1.000» é mil, «1.000,50» e «1,5» têm vírgula
// decimal e «1.5» segue um e meio. Um leitor só para os dois filtros (FiltroExtras e ContemExtra); devolve com ponto decimal.
func numeroDigitado(s string) (string, bool) {
	n, ok := num.Texto(num.SemMilhar(s))
	if !ok {
		return "", false
	}
	return n.String(), true
}

func simNao(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "sim", "true", "1", "s":
			return true, true
		case "nao", "não", "false", "0", "n":
			return false, true
		}
	case float64:
		return x != 0, x == 0 || x == 1
	}
	return false, false
}

// ExtrasDe devolve as definições dos campos extras da entidade (para colunas e exportação em outros módulos).
func ExtrasDe(ctx context.Context, tx pgx.Tx, entidade string) ([]CampoExtra, error) {
	return extrasDe(ctx, tx, entidade)
}

// DefsExtras devolve a definição de cada campo extra da entidade, por id: o que ContemExtra pede para entender o que foi digitado.
func DefsExtras(ctx context.Context, tx pgx.Tx, entidade string) (map[string]CampoExtra, error) {
	defs, err := extrasDe(ctx, tx, entidade)
	if err != nil {
		return nil, err
	}
	out := make(map[string]CampoExtra, len(defs))
	for _, d := range defs {
		out[d.ID.String()] = d
	}
	return out, nil
}

// FiltroExtras monta o documento de contenção (jsonb @>) para filtrar por campos extras. Cada item é «id:valor». Só campos marcados como
// «filtráveis» entram, o que mantém o filtro no índice GIN. Devolve nil quando não há filtro.
func FiltroExtras(ctx context.Context, tx pgx.Tx, entidade string, pares []string) ([]byte, error) {
	if len(pares) == 0 {
		return nil, nil
	}
	defs, err := extrasDe(ctx, tx, entidade)
	if err != nil {
		return nil, err
	}
	porID := map[string]CampoExtra{}
	for _, d := range defs {
		porID[d.ID.String()] = d
	}
	doc := map[string]any{}
	f := apperr.Fields{}
	for _, p := range separarPares(pares) {
		id, val, ok := strings.Cut(p, ":")
		id, val = strings.TrimSpace(id), strings.TrimSpace(val)
		d, existe := porID[id]
		campo := "campo"
		switch {
		case !ok || !existe:
			f.Add(campo, "Campo extra desconhecido no filtro.")
		case !d.Filtravel:
			f.Add(campo, d.Nome+" não está habilitado como filtro. Marque «Usar como filtro» na definição do campo.")
		case val == "":
			continue
		default:
			switch d.Tipo {
			case "numero":
				if n, ok := numeroDigitado(val); ok && reNumeroFiltro.MatchString(n) {
					doc[id] = json.Number(n)
				} else {
					f.Add(campo, d.Nome+" deve ser um número.")
				}
			case "data":
				if _, okData := br.DataISO(val); !okData {
					f.Add(campo, d.Nome+": use AAAA-MM-DD.")
				} else {
					doc[id] = val
				}
			case "sim_nao":
				b, ok := simNao(val)
				if !ok {
					f.Add(campo, d.Nome+": use sim ou não.")
				} else {
					doc[id] = b
				}
			case "multipla":
				doc[id] = []string{val}
			default:
				doc[id] = val
			}
		}
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	if len(doc) == 0 {
		return nil, nil
	}
	return json.Marshal(doc)
}

// TextoExtra formata o valor de um campo extra para a planilha de exportação.
func TextoExtra(d CampoExtra, v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "Sim"
		}
		return "Não"
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		if d.Tipo == "numero" {
			return br.Numero(s) // planilha e impressão: «1.234,5»
		}
		return s
	case []any:
		partes := make([]string, 0, len(x))
		for _, e := range x {
			partes = append(partes, fmt.Sprint(e))
		}
		return strings.Join(partes, "; ")
	case string:
		if d.Tipo == "data" && len(x) == 10 {
			return x[8:10] + "/" + x[5:7] + "/" + x[0:4]
		}
		return x
	}
	return fmt.Sprint(v)
}

// ValorExtraSQL é o texto do valor de um campo extra no jsonb `coluna` (ex.: «l.campos_extras»): sim/não por extenso e várias
// escolhas separadas por «; ». `chave` é o SQL do id do campo: o parâmetro do chamador quando o id veio do pedido; entre aspas só
// o uuid lido do banco.
func ValorExtraSQL(coluna, chave string) string {
	v, t := coluna+"->("+chave+")::text", coluna+"->>("+chave+")::text"
	return "CASE jsonb_typeof(" + v + ") WHEN 'boolean' THEN CASE WHEN " + t + "='true' THEN 'Sim' ELSE 'Não' END" +
		" WHEN 'array' THEN array_to_string(ARRAY(SELECT jsonb_array_elements_text(" + v + ")), '; ') ELSE " + t + " END"
}

// ContemExtra acrescenta o filtro «campo_extra» / «valor_extra» (contém) das listas (lançamentos, vendas, itens) e dos relatórios. `d` é a
// definição do campo (vazia se ele não existe mais): o que foi digitado vai ao formato guardado. Nos campos de escolha, o valor igual a uma
// opção vale exato («P» não acha «PP»); um pedaço que não é opção (filtro salvo antigo) continua valendo como «contém».
func ContemExtra(c *db.Condicoes, coluna, id string, d CampoExtra, valor string) {
	termo := termoExtra(d.Tipo, valor)
	if (d.Tipo == "lista" || d.Tipo == "multipla") && slices.ContainsFunc(d.Opcoes, func(o string) bool { return strings.EqualFold(o, termo) }) {
		v := coluna + "->(?1)::text"
		c.AddArgs("EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE jsonb_typeof("+v+") WHEN 'array' THEN "+v+" ELSE jsonb_build_array("+v+") END) e WHERE lower(e) = lower(?2))", id, termo)
		return
	}
	c.AddArgs("("+ValorExtraSQL(coluna, "?1")+") ILIKE ?2", id, db.Contem(termo))
}

// termoExtra leva o digitado ao texto de ValorExtraSQL: «nao» → «Não», «1,5» → «1.5», «1.000» → «1000», «31/12/2026» → AAAA-MM-DD, CPF/CNPJ sem
// pontuação. O que não é um valor inteiro do tipo (um pedaço, ex.: «2026-01») segue como foi digitado.
func termoExtra(tipo, valor string) string {
	valor = strings.TrimSpace(valor)
	switch tipo {
	case "sim_nao":
		if b, ok := simNao(valor); ok {
			return TextoExtra(CampoExtra{}, b)
		}
	case "numero":
		if n, ok := numeroDigitado(valor); ok {
			return n
		}
	case "data":
		if iso, ok := dataDaPlanilha(valor, false, br.HojeData()); ok && iso != "" {
			return iso
		}
	case "cpf":
		if d := br.Digits(valor); d != "" {
			return d
		}
	case "cnpj":
		if d := br.DocCNPJ(valor); d != "" { // só pontuação não vira «vazio», que acharia tudo
			return d
		}
	}
	return valor
}
