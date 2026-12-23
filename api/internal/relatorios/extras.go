package relatorios

// Campos extras como colunas e filtro dos relatórios de cadastros e de lançamentos (ref. 06 e 09). O relatório diz de quais
// entidades são os campos (Def.Extras); o service acrescenta as colunas (desmarcadas) e os filtros «campo_extra» e «valor_extra»
// junto com as outras colunas dinâmicas. Empresa sem campo extra: nada muda, nem o SQL.

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/db"
)

type campoExtraRel struct {
	ID   uuid.UUID
	Nome string
	Tipo string
}

func (c campoExtraRel) coluna() string { return "extra_" + strings.ReplaceAll(c.ID.String(), "-", "") }

// sql é o texto do valor no jsonb `campos_extras` da tabela `alias`: sim/não por extenso, várias escolhas separadas por «; ».
// O id vem do banco (uuid), nunca do pedido.
func (c campoExtraRel) sql(alias string) string {
	k := "'" + c.ID.String() + "'"
	v, t := alias+".campos_extras->"+k, alias+".campos_extras->>"+k
	return "CASE jsonb_typeof(" + v + ") WHEN 'boolean' THEN CASE WHEN " + t + "='true' THEN 'Sim' ELSE 'Não' END" +
		" WHEN 'array' THEN array_to_string(ARRAY(SELECT jsonb_array_elements_text(" + v + ")), '; ') ELSE " + t + " END"
}

// comExtras acrescenta a `d` (já copiado pelo chamador) as colunas e os filtros dos campos extras das entidades do relatório.
func comExtras(ctx context.Context, tx pgx.Tx, d *Def) error {
	var campos []campoExtraRel
	for _, entidade := range d.Extras {
		defs, err := cadastros.ExtrasDe(ctx, tx, entidade)
		if err != nil {
			return err
		}
		for _, x := range defs {
			campos = append(campos, campoExtraRel{ID: x.ID, Nome: x.Nome, Tipo: x.Tipo})
		}
	}
	if len(campos) == 0 {
		return nil
	}
	opcoes := make([]RelatorioOpcao, len(campos))
	for i, x := range campos {
		tipo := TipoTexto
		switch x.Tipo {
		case "numero":
			tipo = TipoNumero
		case "data":
			tipo = TipoData
		}
		d.Info.Colunas = append(d.Info.Colunas, RelatorioColuna{ID: x.coluna(), Titulo: x.Nome, Tipo: tipo})
		opcoes[i] = RelatorioOpcao{Valor: x.ID.String(), Rotulo: x.Nome}
	}
	d.Info.Filtros = append(d.Info.Filtros,
		RelatorioFiltro{ID: "campo_extra", Rotulo: "Campo personalizado", Tipo: TipoEscolha, Opcoes: opcoes},
		RelatorioFiltro{ID: "valor_extra", Rotulo: "Valor do campo personalizado", Tipo: TipoTexto})
	d.extras = campos
	return nil
}

// extrasEscolhidos são os campos extras entre as colunas do pedido, na ordem delas.
func (c Consulta) extrasEscolhidos() []campoExtraRel {
	var out []campoExtraRel
	for _, col := range c.Colunas {
		for _, x := range c.Extras {
			if x.coluna() == col.ID {
				out = append(out, x)
			}
		}
	}
	return out
}

// colunasExtras são as colunas do SELECT («, expressão AS extra_…») dos campos extras escolhidos; vazio sem nenhum.
func (c Consulta) colunasExtras(alias string) string {
	var b strings.Builder
	for _, x := range c.extrasEscolhidos() {
		b.WriteString("," + x.sql(alias) + " " + x.coluna())
	}
	return b.String()
}

// filtrarExtra acrescenta a condição do filtro «campo_extra» (contém, como na lista de lançamentos). Sem campo ou sem valor,
// não faz nada.
func (c Consulta) filtrarExtra(b *db.Condicoes, alias string) {
	v := c.F["valor_extra"]
	if v == "" {
		return
	}
	for _, x := range c.Extras {
		if x.ID.String() == c.F["campo_extra"] {
			b.Add("("+x.sql(alias)+") ILIKE ?", db.Contem(v))
		}
	}
}
