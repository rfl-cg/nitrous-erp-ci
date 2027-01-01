package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/concorrentes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type CompararPrecosIn struct {
	Busca     string `json:"busca,omitempty" jsonschema:"parte do nome do item"`
	MaisCaros bool   `json:"mais_caros,omitempty" jsonschema:"true: apenas os itens com preço acima do menor concorrente"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type RankingPrecoIn struct {
	ItemID string `json:"item_id" jsonschema:"id (uuid) do item do cadastro"`
}

type LinhaPrecoConcorrenteIn struct {
	Nome          string `json:"nome" jsonschema:"nome do produto como o concorrente o vende"`
	PrecoCentavos int64  `json:"preco_centavos" minimum:"1" maximum:"100000000" jsonschema:"preço da embalagem cheia, em centavos (R$ 1,99 = 199)"`
	Qtd           int    `json:"qtd,omitempty" minimum:"1" maximum:"1000" jsonschema:"quantas unidades o preço cobre (combo); padrão 1"`
	Unidade       string `json:"unidade,omitempty" jsonschema:"un, cx, pct, kg..."`
	ItemID        string `json:"item_id,omitempty" jsonschema:"id (uuid) do item do cadastro, se souber"`
}

type RegistrarPrecosConcorrenteIn struct {
	EmpresaID string                    `json:"empresa_id" jsonschema:"id (uuid) do concorrente (veja listar_concorrentes)"`
	ValidoDe  string                    `json:"valido_de,omitempty" jsonschema:"AAAA-MM-DD, início da validade da oferta (padrão: hoje)"`
	ValidoAte string                    `json:"valido_ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Linhas    []LinhaPrecoConcorrenteIn `json:"linhas" maxItems:"1000" jsonschema:"os preços a gravar (lançamento manual, sem leitura por IA)"`
}

type CriarConcorrenteIn struct {
	Nome string `json:"nome" jsonschema:"nome do concorrente (até 120 caracteres; não pode repetir)"`
}

type AtualizarConcorrenteIn struct {
	ID    string `json:"id" jsonschema:"id (uuid) do concorrente (veja listar_concorrentes)"`
	Nome  string `json:"nome" jsonschema:"nome do concorrente (até 120 caracteres); envie o atual se quiser apenas ativar ou desativar"`
	Ativo *bool  `json:"ativo,omitempty" jsonschema:"false desativa o concorrente no monitor, true ativa; vazio mantém o atual"`
}

type ListarEnviosConcorrentesIn struct {
	EmpresaID string `json:"empresa_id,omitempty" jsonschema:"apenas os envios deste concorrente (uuid); vazio: todos"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina int    `json:"por_pagina,omitempty" jsonschema:"itens por página (padrão 25, máximo 100)"`
}

type ListarSemLigacaoIn struct {
	Busca     string `json:"busca,omitempty" jsonschema:"parte do nome do produto do concorrente"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina int    `json:"por_pagina,omitempty" jsonschema:"itens por página (padrão 25, máximo 200)"`
}

type LigarProdutoConcorrenteIn struct {
	ProdutoID string `json:"produto_id" jsonschema:"id (uuid) do produto do concorrente (consulte listar_produtos_sem_ligacao_concorrentes)"`
	ItemID    string `json:"item_id,omitempty" jsonschema:"id (uuid) do item do cadastro; vazio desfaz a ligação"`
}

type ConcorrentesOut struct {
	Itens []concorrentes.MonitorEmpresa `json:"itens"`
}

// addConcorrentes (LX-09, MCP-07b): agentes consultam o monitor de preços (comparação, ranking top-3), cuidam dos concorrentes e
// dos envios, ligam produtos a itens e lançam preços à mão. Ficam na tela, por uma pessoa (exceções com motivo em
// mcpparidade/dominios_test.go): a leitura do encarte por IA (gasta com provedor pago), as páginas do encarte (arquivo binário) e o
// teto diário de gasto de IA (um agente não eleva o próprio limite de gasto).
func addConcorrentes(b *builder, d Deps) {
	b.em(acesso.IACanais)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_concorrentes", Description: "Lista os concorrentes monitorados no monitor de preços.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ConcorrentesOut, error) {
			l, err := d.Concorrentes.ListarEmpresas(ctx)
			return ConcorrentesOut{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "comparar_precos_concorrentes", Description: "Compara, por item do cadastro, o nosso preço com o menor preço dos concorrentes (último preço de cada um). Ordena de onde estamos mais caros para onde estamos mais baratos.", Annotations: ro},
		func(ctx context.Context, in CompararPrecosIn) (concorrentes.MonitorComparadosPagina, error) {
			return d.Concorrentes.Comparados(ctx, concorrentes.FiltroComparados{Busca: in.Busca, MaisCaros: in.MaisCaros, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ranking_preco_item", Description: "Top-3 dos concorrentes mais baratos para um item, o último preço de cada concorrente e o histórico recente. Custo e margem só aparecem para quem pode ver custos.", Annotations: ro},
		func(ctx context.Context, in RankingPrecoIn) (concorrentes.MonitorRanking, error) {
			//uid:ok devolve concorrentes.ErrIDInvalido (erro do pacote), não apperr.InvalidMsg
			id, err := uuid.Parse(in.ItemID)
			if err != nil {
				return concorrentes.MonitorRanking{}, concorrentes.ErrIDInvalido
			}
			return d.Concorrentes.Ranking(ctx, id)
		})
	def(b, &mcp.Tool{Name: "registrar_precos_concorrente", Description: "Salva preços de um concorrente informados manualmente (sem IA): cria o envio e salva as linhas de uma só vez. O preço é o da embalagem cheia, em centavos.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in RegistrarPrecosConcorrenteIn) (concorrentes.MonitorEnvio, error) {
			//uid:ok devolve concorrentes.ErrIDInvalido (erro do pacote), não apperr.InvalidMsg
			emp, err := uuid.Parse(in.EmpresaID)
			if err != nil {
				return concorrentes.MonitorEnvio{}, concorrentes.ErrIDInvalido
			}
			linhas := make([]concorrentes.MonitorLinha, 0, len(in.Linhas))
			for _, l := range in.Linhas {
				x := concorrentes.MonitorLinha{Nome: l.Nome, PrecoCentavos: l.PrecoCentavos, Qtd: max(l.Qtd, 1), Unidade: l.Unidade}
				if l.ItemID != "" {
					//uid:ok devolve concorrentes.ErrIDInvalido (erro do pacote), não apperr.InvalidMsg
					id, err := uuid.Parse(l.ItemID)
					if err != nil {
						return concorrentes.MonitorEnvio{}, concorrentes.ErrIDInvalido
					}
					x.ItemID = &id
				}
				linhas = append(linhas, x)
			}
			e, err := d.Concorrentes.CriarEnvio(ctx, concorrentes.MonitorEnvioIn{EmpresaID: emp, Tipo: "manual", ValidoDe: in.ValidoDe, ValidoAte: in.ValidoAte})
			if err != nil {
				return e, err
			}
			return d.Concorrentes.Gravar(ctx, e.ID, concorrentes.MonitorGravarIn{Linhas: linhas})
		})
	def(b, &mcp.Tool{Name: "criar_concorrente", Description: "Cadastra um concorrente no monitor de preços (o nome não pode repetir). Devolve o id, usado em registrar_precos_concorrente.", Annotations: escrita},
		func(ctx context.Context, in CriarConcorrenteIn) (concorrentes.MonitorEmpresa, error) {
			return d.Concorrentes.CriarEmpresa(ctx, in.Nome)
		})
	def(b, &mcp.Tool{Name: "atualizar_concorrente", Description: "Renomeia, ativa ou desativa um concorrente no monitor de preços. Desativado, ele sai da comparação e do ranking; o histórico é mantido.", Annotations: escrita},
		func(ctx context.Context, in AtualizarConcorrenteIn) (concorrentes.MonitorEmpresa, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return concorrentes.MonitorEmpresa{}, err
			}
			ativo := true
			if in.Ativo != nil {
				ativo = *in.Ativo
			} else { // vazio = mantém: lê o estado atual
				lista, err := d.Concorrentes.ListarEmpresas(ctx)
				if err != nil {
					return concorrentes.MonitorEmpresa{}, err
				}
				for _, e := range lista {
					if e.ID == id {
						ativo = e.Ativo
					}
				}
			}
			return d.Concorrentes.EditarEmpresa(ctx, id, in.Nome, ativo)
		})
	def(b, &mcp.Tool{Name: "gasto_ia_concorrentes", Description: "Gasto de IA do monitor de preços hoje e no mês, contra o teto diário (em micro-dólares), e se a leitura por IA está ativada. O teto só pode ser alterado na tela.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (concorrentes.MonitorGasto, error) {
			return d.Concorrentes.Gasto(ctx)
		})
	def(b, &mcp.Tool{Name: "listar_envios_concorrentes", Description: "Lista os envios de preços de concorrentes (encartes lidos e lançamentos manuais), do mais recente para o mais antigo, com situação, linhas lidas e gravadas e custo de IA; traz também o total do mês.", Annotations: ro},
		func(ctx context.Context, in ListarEnviosConcorrentesIn) (concorrentes.MonitorEnviosPagina, error) {
			emp := uuid.Nil
			if p, err := uidPonteiro(in.EmpresaID, "empresa_id"); err != nil {
				return concorrentes.MonitorEnviosPagina{}, err
			} else if p != nil {
				emp = *p
			}
			return d.Concorrentes.ListarEnvios(ctx, emp, in.Pagina, in.PorPagina)
		})
	def(b, &mcp.Tool{Name: "ver_envio_concorrente", Description: "Um envio de preços de concorrente com as linhas à espera de conferência (rascunho lido pela IA) ou o resumo do que gravou.", Annotations: ro},
		func(ctx context.Context, in IDIn) (concorrentes.MonitorEnvio, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return concorrentes.MonitorEnvio{}, err
			}
			return d.Concorrentes.Envio(ctx, id)
		})
	def(b, &mcp.Tool{Name: "descartar_envio_concorrente", Description: "Descarta um envio ainda aberto (rascunho ou lido) sem gravar preço algum; as linhas à espera de conferência se perdem. Envio já gravado ou descartado é recusado.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (concorrentes.MonitorEnvio, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return concorrentes.MonitorEnvio{}, err
			}
			return d.Concorrentes.Descartar(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_produtos_sem_ligacao_concorrentes", Description: "Produtos de concorrentes ainda não vinculados a um item do cadastro, com o último preço registrado; apenas os vinculados entram na comparação. Use ligar_produto_concorrente para vincular.", Annotations: ro},
		func(ctx context.Context, in ListarSemLigacaoIn) (concorrentes.MonitorSemLigacaoPagina, error) {
			return d.Concorrentes.SemLigacao(ctx, in.Busca, in.Pagina, in.PorPagina)
		})
	def(b, &mcp.Tool{Name: "ligar_produto_concorrente", Description: "Vincula (ou, com item_id vazio, desvincula) um produto de concorrente a um item do cadastro; com o vínculo, o preço entra na comparação e no ranking do item.", Annotations: escrita},
		func(ctx context.Context, in LigarProdutoConcorrenteIn) (LigacaoConcorrenteOut, error) {
			prod, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return LigacaoConcorrenteOut{}, err
			}
			item, err := uidPonteiro(in.ItemID, "item_id")
			if err != nil {
				return LigacaoConcorrenteOut{}, err
			}
			if err := d.Concorrentes.LigarProduto(ctx, prod, item); err != nil {
				return LigacaoConcorrenteOut{}, err
			}
			return LigacaoConcorrenteOut{ProdutoID: in.ProdutoID, ItemID: in.ItemID, Ligado: item != nil}, nil
		})
}

// LigacaoConcorrenteOut é a resposta de ligar_produto_concorrente.
type LigacaoConcorrenteOut struct {
	ProdutoID string `json:"produto_id"`
	ItemID    string `json:"item_id,omitempty"`
	Ligado    bool   `json:"ligado"`
}
