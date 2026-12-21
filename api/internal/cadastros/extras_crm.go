package cadastros

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// Peças do motor de campos extras usadas por mais de um módulo (clientes, oportunidades e prospecção do CRM): filtro pelo índice GIN do
// jsonb, texto para exportação e a resposta sim/não. A definição continua na tabela campos_extras (CRM-G15).

// reNumeroFiltro: número do filtro de campo extra (ponto decimal, sem expoente); vai ao jsonb como json.Number, sem passar por float64.
var reNumeroFiltro = regexp.MustCompile(`^-?\d{1,15}(\.\d{1,6})?$`)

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
	for _, p := range pares {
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
				if !reNumeroFiltro.MatchString(strings.ReplaceAll(val, ",", ".")) {
					f.Add(campo, d.Nome+" deve ser um número.")
				} else {
					doc[id] = json.Number(strings.ReplaceAll(val, ",", "."))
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
		return strconv.FormatFloat(x, 'f', -1, 64)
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
