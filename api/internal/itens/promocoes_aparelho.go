package itens

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// Vendas em campo (campo-54): o aparelho do vendedor mostra o preço «de/por» também sem sinal. Para isso leva as promoções ativas da
// loja com a vigência e repete a conta de `CalcularPromocoes` (`apps/web/src/pages/campo/promocoes-calculo.ts`, conferida pelos mesmos
// casos de `testdata/promocoes_casos.json`). O servidor segue sendo quem decide: o pedido é calculado de novo ao gravar.

type PromocaoAparelhoAlvo struct {
	ItemID  *uuid.UUID `json:"item_id,omitempty" required:"false"`
	GrupoID *uuid.UUID `json:"grupo_id,omitempty" required:"false"`
	Qtd     string     `json:"qtd" doc:"Combo: quantidade de cada componente"`
}

type PromocaoAparelho struct {
	ID          uuid.UUID              `json:"id"`
	Nome        string                 `json:"nome"`
	Tipo        string                 `json:"tipo" doc:"percentual, preco_fixo, leve_n_pague_m ou combo"`
	Escopo      string                 `json:"escopo" doc:"item, grupo ou pedido"`
	Valor       string                 `json:"valor"`
	LeveN       int                    `json:"leve_n"`
	PagueM      int                    `json:"pague_m"`
	QtdMinima   string                 `json:"qtd_minima"`
	ValorMinimo string                 `json:"valor_minimo"`
	Prioridade  int                    `json:"prioridade"`
	Criada      string                 `json:"criada" doc:"Instante em UTC: desempata promoções de mesma prioridade"`
	Inicio      string                 `json:"inicio" doc:"AAAA-MM-DD; vazio = sem começo"`
	Fim         string                 `json:"fim" doc:"AAAA-MM-DD, incluída; vazio = sem fim"`
	Alvos       []PromocaoAparelhoAlvo `json:"alvos"`
}

// PromocoesDoAparelhoTx devolve as promoções ativas da loja que valem hoje ou ainda vão valer, na ordem do cadastro.
func PromocoesDoAparelhoTx(ctx context.Context, tx pgx.Tx, loja uuid.UUID) ([]PromocaoAparelho, error) {
	ps, err := promocoesDaLoja(ctx, tx, loja, br.Hoje(), true)
	if err != nil {
		return nil, err
	}
	out := make([]PromocaoAparelho, len(ps))
	for i, p := range ps {
		o := PromocaoAparelho{ID: p.ID, Nome: p.Nome, Tipo: p.Tipo, Escopo: p.Escopo, Valor: p.Valor.String(), LeveN: p.LeveN, PagueM: p.PagueM,
			QtdMinima: p.QtdMinima.String(), ValorMinimo: p.ValorMinimo.String(), Prioridade: p.Prioridade, Criada: p.Criada.UTC().Format(timeOrdenavel),
			Inicio: p.Inicio, Fim: p.Fim, Alvos: make([]PromocaoAparelhoAlvo, len(p.Alvos))}
		for j, a := range p.Alvos {
			o.Alvos[j] = PromocaoAparelhoAlvo{ItemID: a.ItemID, GrupoID: a.GrupoID, Qtd: a.Qtd.String()}
		}
		out[i] = o
	}
	return out, nil
}

// timeOrdenavel tem largura fixa: o aparelho compara o texto para desempatar como o servidor compara o instante.
const timeOrdenavel = "2006-01-02T15:04:05.000000Z"
