package entregas

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// ENT-04: lista de separação da carga. Lê a mesma tabela de separação (entrega_separacao_itens) que o entregador marca;
// nada é gravado aqui. Marcar como separado continua sendo PUT /entregas/{id}/separacao (Separar).

type LinhaListaSeparacao struct {
	ID         uuid.UUID `json:"id" doc:"Id da linha de separação: é o que PUT /entregas/{id}/separacao recebe"`
	ParadaID   uuid.UUID `json:"parada_id"`
	Ordem      int       `json:"ordem" doc:"Posição da parada na rota"`
	Quantidade string    `json:"quantidade"`
	Separado   string    `json:"separado"`
}

type ProdutoListaSeparacao struct {
	ItemID       uuid.UUID             `json:"item_id"`
	Nome         string                `json:"nome"`
	Variacao     string                `json:"variacao"`
	CodigoBarras string                `json:"codigo_barras"`
	Unidade      string                `json:"unidade"`
	Quantidade   string                `json:"quantidade" doc:"Soma de todas as paradas"`
	Separado     string                `json:"separado" doc:"O que já foi para o carro"`
	Completo     bool                  `json:"completo"`
	Linhas       []LinhaListaSeparacao `json:"linhas" doc:"Origem da soma, na ordem de carregamento (última parada primeiro)"`
	Localizacao  string                `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	FotoID       *uuid.UUID            `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto (GET /campo/foto/{id})"`
}

type ParadaListaSeparacao struct {
	ParadaID    uuid.UUID              `json:"parada_id"`
	PedidoID    uuid.UUID              `json:"pedido_id"`
	NumeroVenda int64                  `json:"numero_venda"`
	Ordem       int                    `json:"ordem" doc:"Posição na rota (1 = primeira a entregar)"`
	Status      string                 `json:"status" enum:"pendente,chegou,entregue,nao_entregue,adiada"`
	ClienteNome string                 `json:"cliente_nome"`
	Endereco    string                 `json:"endereco" sensivel:"contato"`
	Completo    bool                   `json:"completo"`
	Itens       []SeparacaoItemEntrega `json:"itens"`
}

type ListaSeparacaoEntrega struct {
	CargaID        uuid.UUID               `json:"carga_id"`
	Numero         int64                   `json:"numero"`
	Status         string                  `json:"status" enum:"separando,pronta,em_rota,concluida,cancelada"`
	LojaNome       string                  `json:"loja_nome"`
	EntregadorNome string                  `json:"entregador_nome"`
	ConferidaPapel bool                    `json:"conferida_papel"`
	Completa       bool                    `json:"completa" doc:"Tudo separado"`
	Produtos       []ProdutoListaSeparacao `json:"produtos" doc:"Itens de todas as vendas juntos, por produto (e variação)"`
	Paradas        []ParadaListaSeparacao  `json:"paradas" doc:"O que ainda é de carregar, em ordem inversa da rota: a última parada é carregada primeiro. Sem as já entregues nem as que voltaram sem entrega"`
	Entregues      []ParadaListaSeparacao  `json:"entregues" doc:"Paradas já entregues: não entram nos totais de carregamento"`
}

// ListaSeparacao monta a lista consolidada da carga. Mesmas permissões e conferência de loja de Obter.
func (s *Service) ListaSeparacao(ctx context.Context, id uuid.UUID) (ListaSeparacaoEntrega, error) {
	c, err := s.Obter(ctx, id)
	if err != nil {
		return ListaSeparacaoEntrega{}, err
	}
	return montarListaSeparacao(c), nil
}

func montarListaSeparacao(c CargaEntrega) ListaSeparacaoEntrega {
	out := ListaSeparacaoEntrega{CargaID: c.ID, Numero: c.Numero, Status: c.Status, LojaNome: c.LojaNome, EntregadorNome: c.EntregadorNome,
		ConferidaPapel: c.ConferidaPapel, Completa: true, Produtos: []ProdutoListaSeparacao{}, Paradas: []ParadaListaSeparacao{}, Entregues: []ParadaListaSeparacao{}}
	type chave struct {
		item     uuid.UUID
		variacao string
		unidade  string
	}
	idx := map[chave]int{}
	totQ, totS := []decimal.Decimal{}, []decimal.Decimal{}
	for i := len(c.Paradas) - 1; i >= 0; i-- { // ordem inversa: a última parada entra primeiro no carro
		p := c.Paradas[i]
		if p.Status == ParadaNaoEntregue {
			continue // voltou sem entrega: não há o que carregar para ela (a mesma regra de Separar para «completa»)
		}
		feita := p.Status == ParadaEntregue
		pl := ParadaListaSeparacao{ParadaID: p.ID, PedidoID: p.PedidoID, NumeroVenda: p.NumeroVenda, Ordem: p.Ordem, Status: p.Status,
			ClienteNome: p.ClienteNome, Endereco: p.Endereco, Completo: true, Itens: p.Itens}
		if feita { // já entregue: não entra nos totais de carregar, aparece à parte
			for _, it := range p.Itens {
				q := num.DecOuZero(it.Quantidade)
				sep := num.DecOuZero(it.Separado)
				if sep.LessThan(q) {
					pl.Completo = false
				}
			}
			out.Entregues = append(out.Entregues, pl)
			continue
		}
		for _, it := range p.Itens {
			q := num.DecOuZero(it.Quantidade)
			sep := num.DecOuZero(it.Separado)
			if sep.LessThan(q) {
				pl.Completo = false
				out.Completa = false
			}
			k := chave{it.ItemID, it.Variacao, it.Unidade}
			j, ok := idx[k]
			if !ok {
				j = len(out.Produtos)
				idx[k] = j
				out.Produtos = append(out.Produtos, ProdutoListaSeparacao{ItemID: it.ItemID, Nome: it.Nome, Variacao: it.Variacao, CodigoBarras: it.CodigoBarras, Unidade: it.Unidade, Localizacao: it.Localizacao, FotoID: it.FotoID, Linhas: []LinhaListaSeparacao{}})
				totQ, totS = append(totQ, decimal.Zero), append(totS, decimal.Zero)
			}
			totQ[j], totS[j] = totQ[j].Add(q), totS[j].Add(sep)
			out.Produtos[j].Linhas = append(out.Produtos[j].Linhas, LinhaListaSeparacao{ID: it.ID, ParadaID: p.ID, Ordem: p.Ordem, Quantidade: it.Quantidade, Separado: it.Separado})
		}
		out.Paradas = append(out.Paradas, pl)
	}
	for j := range out.Produtos {
		out.Produtos[j].Quantidade, out.Produtos[j].Separado = totQ[j].StringFixed(3), totS[j].StringFixed(3)
		out.Produtos[j].Completo = totS[j].GreaterThanOrEqual(totQ[j])
	}
	return out
}
