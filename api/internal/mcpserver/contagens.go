package mcpserver

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
)

// LX-08: contagem de estoque. Quem só conta (chave com escopo de escrita e sem leitura) não enxerga o saldo do sistema: as ferramentas de contar
// (listar_contagens_abertas, achar_produto_contagem, registrar_leitura_contagem, minhas_leituras_contagem) nunca devolvem saldo; a proposta
// de ajuste (ver_contagem, listar_contagens) é de quem tem estoque.contagens.ver. Aprovar a diferença grande é só de pessoa logada (não existe ferramenta).

type ContagemIDIn struct {
	ContagemID string `json:"contagem_id" jsonschema:"id (uuid) da contagem (listar_contagens)"`
}

type ListarContagensIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	Status string `json:"status,omitempty" jsonschema:"aberta, fechada, desfeita ou cancelada (vazio: todas)"`
	De     string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate    string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type CoberturaCiclicaIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	Classe string `json:"classe,omitempty" jsonschema:"A, B ou C: apenas os atrasados desta classe (vazio: todas)"`
	Ordem  string `json:"ordem,omitempty" jsonschema:"atraso (padrão) ou nome"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type ContagensAbertasIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
}

type AcharProdutoContagemIn struct {
	ContagemID string `json:"contagem_id" jsonschema:"id (uuid) da contagem"`
	Codigo     string `json:"codigo,omitempty" jsonschema:"código de barras ou código lido"`
	Busca      string `json:"busca,omitempty" jsonschema:"nome do produto, quando não há código"`
}

type LeituraContagemIn struct {
	ContagemID string `json:"contagem_id" jsonschema:"id (uuid) da contagem"`
	estoque.ContagemLeituraInput
}

type RecontagemIn struct {
	ContagemID string `json:"contagem_id" jsonschema:"id (uuid) da contagem"`
	estoque.ContagemItensInput
}

type ContagensAbertasOut struct {
	Contagens []estoque.ContagemAberta `json:"contagens"`
}

func addContagens(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_contagens", Description: "Contagens de estoque da loja (inventários por leitor), com produtos contados, diferenças e, nas fechadas, sobra e perda em R$. Requer estoque.contagens.ver (a chave de leitura). 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarContagensIn) (estoque.Pagina[estoque.ContagemResumo], error) {
			return d.Estoque.ListarContagens(ctx, estoque.FiltroContagens{LojaID: in.LojaID, Status: in.Status, Periodo: estoque.Periodo{De: in.De, Ate: in.Ate}, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "sugestao_contagem_ciclica", Description: "Rodada de contagem sugerida para a semana (contagem cíclica, EST-01): produtos da classe A da Curva ABC a cada 30 dias, B a cada 90 e C a cada 180 (frequências da loja), mais os que divergiram na última contagem e os de saldo negativo, no máximo o tamanho da rodada. Somente leitura: nada é aberto nem ajustado (a aceitação é da gerência, em Estoque › Contagens). Vazia quando a contagem cíclica está desativada na loja. Requer estoque.contagens.ver.", Annotations: ro},
		func(ctx context.Context, in ContagensAbertasIn) (estoque.CiclicaSugestao, error) {
			return d.Estoque.SugestaoCiclica(ctx, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "cobertura_contagem_ciclica", Description: "Cobertura da contagem cíclica (EST-06c): de cada classe da Curva ABC (A, B, C), quantos produtos foram contados dentro da frequência configurada na loja e quantos estão atrasados, mais a lista dos atrasados (nunca contados primeiro, depois o mais atrasado; filtro por classe, paginada). Somente leitura. Requer estoque.contagens.ver.", Annotations: ro},
		func(ctx context.Context, in CoberturaCiclicaIn) (estoque.CiclicaCoberturaLista, error) {
			return d.Estoque.CoberturaCiclicaLista(ctx, estoque.FiltroCiclicaAtrasados{LojaID: in.LojaID, Classe: in.Classe, Ordem: in.Ordem, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_contagem", Description: "Uma contagem de estoque com a proposta de ajuste por produto: saldo do sistema no momento da leitura, vendas realizadas durante a contagem (compensadas), contado, diferença, valor e se precisa da aprovação do gerente (diferença acima de 20 % ou de R$ 100). Exibe o saldo do sistema: apenas para quem tem estoque.contagens.ver.", Annotations: ro},
		func(ctx context.Context, in ContagemIDIn) (estoque.ContagemDetalhe, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemDetalhe{}, err
			}
			return d.Estoque.ObterContagem(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_contagens_abertas", Description: "Contagens de estoque abertas da loja, para os contadores. Contagem cega: não retorna saldo nem totais.", Annotations: ro},
		func(ctx context.Context, in ContagensAbertasIn) (ContagensAbertasOut, error) {
			l, err := d.Estoque.ContagensAbertas(ctx, in.LojaID)
			return ContagensAbertasOut{Contagens: l}, err
		})
	def(b, &mcp.Tool{Name: "achar_produto_contagem", Description: "Localiza o produto de uma contagem pelo código lido ou pelo nome. Contagem cega: devolve apenas a identificação (nome, variação, códigos, unidade), nunca o saldo do sistema.", Annotations: ro},
		func(ctx context.Context, in AcharProdutoContagemIn) (ContagemProdutosOut, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return ContagemProdutosOut{}, err
			}
			l, err := d.Estoque.ProdutosParaContar(ctx, id, in.Codigo, in.Busca)
			return ContagemProdutosOut{Produtos: l}, err
		})
	def(b, &mcp.Tool{Name: "minhas_leituras_contagem", Description: "O que esta chave já contou numa contagem e os produtos que a gerência pediu para contar novamente. Contagem cega: sem saldo do sistema.", Annotations: ro},
		func(ctx context.Context, in ContagemIDIn) (estoque.ContagemMinhas, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemMinhas{}, err
			}
			return d.Estoque.MinhasLeituras(ctx, id)
		})
	def(b, &mcp.Tool{Name: "abrir_contagem", Description: "Abre uma contagem de estoque (sessão da loja e da área) para os contadores lerem os códigos. Nada muda no estoque até o fechamento. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in estoque.ContagemInput) (estoque.ContagemDetalhe, error) {
			return d.Estoque.AbrirContagem(ctx, in)
		})
	def(b, &mcp.Tool{Name: "registrar_leitura_contagem", Description: "Registra a quantidade contada de um produto numa contagem aberta (contagem cega: a resposta nunca traz o saldo do sistema). Informe contagem_id, item_id, quantidade e uma chave única (repetir a chamada com a mesma chave não duplica). modo somar (padrão) acrescenta ao que esta chave já contou do produto; substituir sobrepõe. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in LeituraContagemIn) (estoque.ContagemLeitura, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemLeitura{}, err
			}
			return d.Estoque.RegistrarLeitura(ctx, id, in.ContagemLeituraInput)
		})
	def(b, &mcp.Tool{Name: "pedir_recontagem", Description: "Pede que produtos de uma contagem aberta sejam contados novamente: as leituras anteriores deles deixam de valer. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in RecontagemIn) (estoque.ContagemDetalhe, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemDetalhe{}, err
			}
			return d.Estoque.PedirRecontagem(ctx, id, in.ItemIDs)
		})
	def(b, &mcp.Tool{Name: "fechar_contagem", Description: "Fecha a contagem e lança o ajuste de cada produto no estoque (movimento de contagem), compensando as vendas feitas depois do bip. Se algum produto tem diferença acima de 20 % ou de R$ 100 sem aprovação, a chamada é recusada: a aprovação é feita por um usuário conectado (Estoque › Contagens). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in ContagemIDIn) (estoque.ContagemDetalhe, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemDetalhe{}, err
			}
			return d.Estoque.FecharContagem(ctx, id, estoque.FecharContagemInput{})
		})
	def(b, &mcp.Tool{Name: "desfazer_contagem", Description: "Desfaz uma contagem fechada há menos de 24 h: estorna os ajustes sem alterar as vendas posteriores. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in ContagemIDIn) (estoque.ContagemDetalhe, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemDetalhe{}, err
			}
			return d.Estoque.DesfazerContagem(ctx, id)
		})
	def(b, &mcp.Tool{Name: "cancelar_contagem", Description: "Cancela uma contagem aberta (nada é lançado no estoque). Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in ContagemIDIn) (estoque.ContagemDetalhe, error) {
			id, err := uid(in.ContagemID, "contagem_id")
			if err != nil {
				return estoque.ContagemDetalhe{}, err
			}
			return d.Estoque.CancelarContagem(ctx, id)
		})
}

type ContagemProdutosOut struct {
	Produtos []estoque.ContagemProduto `json:"produtos"`
}
