package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
)

type ListarGruposIn struct {
	Busca string `json:"busca,omitempty" jsonschema:"parte do nome"`
}

type SalvarUnidadeIn struct {
	edicao.Precondicao
	ID     string `json:"id,omitempty" jsonschema:"id (uuid) da unidade a editar; vazio: criar uma nova"`
	Nome   string `json:"nome" jsonschema:"nome da unidade (ex.: Caixa; até 60 caracteres)"`
	Sigla  string `json:"sigla" jsonschema:"sigla (ex.: CX; até 6 caracteres)"`
	Padrao bool   `json:"padrao,omitempty" jsonschema:"torna esta a unidade padrão dos produtos novos"`
}

type SalvarGrupoIn struct {
	edicao.Precondicao
	ID            string              `json:"id,omitempty" jsonschema:"id (uuid) do grupo a editar; vazio: criar um novo"`
	Nome          string              `json:"nome" jsonschema:"nome do grupo (até 80 caracteres)"`
	PaiID         *uuid.UUID          `json:"pai_id,omitempty" jsonschema:"id (uuid) do grupo pai (listar_grupos_produtos); vazio: grupo de primeiro nível"`
	Slug          string              `json:"slug,omitempty" jsonschema:"endereço do grupo na loja virtual; vazio: gerado do nome"`
	RegrasFiscais []itens.RegraFiscal `json:"regras_fiscais,omitempty" maxItems:"200" jsonschema:"regras fiscais por UF aplicadas aos produtos do grupo"`
}

type SalvarTabelaPrecoIn struct {
	edicao.Precondicao
	ID              string      `json:"id,omitempty" jsonschema:"id (uuid) da tabela de preço a editar; vazio: criar uma nova"`
	Nome            string      `json:"nome" jsonschema:"nome do valor de venda (até 60 caracteres)"`
	Base            string      `json:"base,omitempty" jsonschema:"como iniciar os preços dos produtos na criação: custo (custo com margem, padrão), valor_atual ou fixo"`
	ValorFixo       string      `json:"valor_fixo,omitempty" jsonschema:"preço inicial em reais quando base=fixo"`
	LucroPct        string      `json:"lucro_pct,omitempty" jsonschema:"margem sugerida, em porcentagem"`
	FormaUtilizacao string      `json:"forma_utilizacao,omitempty" jsonschema:"ilimitada (vale para qualquer venda) ou regras"`
	Padrao          bool        `json:"padrao,omitempty" jsonschema:"torna esta a tabela padrão"`
	Ativo           *bool       `json:"ativo,omitempty" jsonschema:"se a tabela pode ser selecionada; vazio: ativa"`
	Lojas           []uuid.UUID `json:"lojas" maxItems:"200" jsonschema:"ids das lojas em que a tabela vale (pelo menos uma)"`
}

type SalvarGradeIn struct {
	edicao.Precondicao
	ID      string   `json:"id,omitempty" jsonschema:"id (uuid) da grade a editar; vazio: criar uma nova"`
	Nome    string   `json:"nome" jsonschema:"nome da grade (ex.: Tamanho; até 60 caracteres)"`
	Valores []string `json:"valores" maxItems:"500" jsonschema:"os valores da grade (ex.: P, M, G); pelo menos um"`
}

type SalvarModeloEtiquetaIn struct {
	edicao.Precondicao
	ID     string               `json:"id,omitempty" jsonschema:"id (uuid) do modelo a editar; vazio: criar um novo"`
	Nome   string               `json:"nome" jsonschema:"nome do modelo (até 60 caracteres)"`
	Config itens.ConfigEtiqueta `json:"config" jsonschema:"tamanho da etiqueta, página, colunas, linhas, margens, fonte e os campos impressos"`
}

type ExcluirGradesIn struct {
	IDs []uuid.UUID `json:"ids" maxItems:"1000" jsonschema:"ids (uuid) das grades a excluir (listar_grades); de 1 a 100"`
}

// MCP-42: cupons, promoções e regras de preço (as mesmas rotas HTTP de /cupons, /promocoes e /tabelas-preco/{id}/regras).
type ListarCuponsIn struct {
	Q        string `json:"q,omitempty" jsonschema:"parte do código ou da descrição"`
	Situacao string `json:"situacao,omitempty" jsonschema:"vigente, agendado, encerrado, esgotado ou inativo"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type SalvarCupomIn struct {
	edicao.Precondicao
	ID          string `json:"id,omitempty" jsonschema:"id (uuid) do cupom a editar; vazio: criar um novo"`
	Codigo      string `json:"codigo" jsonschema:"código que o cliente digita (3 a 30 caracteres: letras, números, - ou _; salvo em maiúsculas)"`
	Descricao   string `json:"descricao,omitempty" jsonschema:"descrição interna (até 200 caracteres)"`
	Tipo        string `json:"tipo" jsonschema:"percentual ou valor"`
	Valor       string `json:"valor" jsonschema:"percentual: de 0,01 a 100; valor: desconto em reais"`
	ValorMinimo string `json:"valor_minimo,omitempty" jsonschema:"o pedido (depois da promoção) precisa atingir este valor em reais"`
	LimiteUsos  *int   `json:"limite_usos,omitempty" minimum:"1" jsonschema:"quantos pedidos podem usar o cupom; vazio: sem limite"`
	Inicio      string `json:"inicio,omitempty" jsonschema:"AAAA-MM-DD, primeiro dia de validade"`
	Fim         string `json:"fim,omitempty" jsonschema:"AAAA-MM-DD, último dia de validade, inclusive"`
	Ativo       *bool  `json:"ativo,omitempty" jsonschema:"se o cupom pode ser usado; vazio: ativo"`
}

type SalvarPromocaoIn struct {
	edicao.Precondicao
	ID          string                    `json:"id,omitempty" jsonschema:"id (uuid) da promoção a editar; vazio: criar uma nova"`
	Nome        string                    `json:"nome" jsonschema:"nome da promoção (até 120 caracteres)"`
	Tipo        string                    `json:"tipo" jsonschema:"percentual, preco_fixo, leve_n_pague_m ou combo"`
	Escopo      string                    `json:"escopo" jsonschema:"item (os alvos são produtos), grupo (os alvos são grupos de produtos) ou pedido (todas as linhas)"`
	Valor       string                    `json:"valor,omitempty" jsonschema:"percentual: de 0 a 100; preco_fixo: preço unitário em reais; combo: preço do combo em reais"`
	LeveN       int                       `json:"leve_n,omitempty" minimum:"0" maximum:"1000" jsonschema:"leve_n_pague_m: quantas unidades o cliente leva"`
	PagueM      int                       `json:"pague_m,omitempty" minimum:"0" maximum:"1000" jsonschema:"leve_n_pague_m: quantas unidades ele paga"`
	QtdMinima   string                    `json:"qtd_minima,omitempty" jsonschema:"cada linha precisa ter pelo menos esta quantidade"`
	ValorMinimo string                    `json:"valor_minimo,omitempty" jsonschema:"as linhas que a promoção alcança precisam somar pelo menos este valor em reais"`
	Inicio      string                    `json:"inicio,omitempty" jsonschema:"AAAA-MM-DD (horário de Brasília)"`
	Fim         string                    `json:"fim,omitempty" jsonschema:"AAAA-MM-DD, último dia, inclusive"`
	Prioridade  int                       `json:"prioridade,omitempty" minimum:"-1000" maximum:"1000" jsonschema:"de -1000 a 1000; a maior vence, e duas promoções que se encontram não podem ter a mesma"`
	Destaque    bool                      `json:"destaque,omitempty" jsonschema:"marca como «Ação da Semana»"`
	Ativo       *bool                     `json:"ativo,omitempty" jsonschema:"se a promoção está ativa; vazio: ativa"`
	Alvos       []itens.PromocaoAlvoInput `json:"alvos,omitempty" maxItems:"200" jsonschema:"produtos ou grupos que a promoção alcança (até 200)"`
	Lojas       []uuid.UUID               `json:"lojas,omitempty" maxItems:"200" jsonschema:"ids das lojas em que se aplica; vazio: todas as lojas"`
}

type SalvarRegraPrecoIn struct {
	edicao.Precondicao
	TabelaID   string     `json:"tabela_id" jsonschema:"id (uuid) da tabela de preço (listar_tabelas_preco)"`
	ID         string     `json:"id,omitempty" jsonschema:"id (uuid) da regra a editar (regras_de_preco); vazio: criar uma nova"`
	Escopo     string     `json:"escopo" jsonschema:"alcance da regra: item, variacao, categoria, marca ou geral"`
	ItemID     *uuid.UUID `json:"item_id,omitempty" jsonschema:"obrigatório nos alcances item e variacao (em variacao, o produto com grade)"`
	GrupoID    *uuid.UUID `json:"grupo_id,omitempty" jsonschema:"obrigatório no alcance categoria (listar_grupos_produtos)"`
	Marca      string     `json:"marca,omitempty" jsonschema:"obrigatório no alcance marca (até 80 caracteres)"`
	ClienteID  *uuid.UUID `json:"cliente_id,omitempty" jsonschema:"regra feita para um cliente; vazio: qualquer cliente"`
	QtdMinima  string     `json:"qtd_minima,omitempty" jsonschema:"aplica-se a partir desta quantidade; vazio: sem mínimo"`
	Inicio     string     `json:"inicio,omitempty" jsonschema:"AAAA-MM-DD"`
	Fim        string     `json:"fim,omitempty" jsonschema:"AAAA-MM-DD"`
	Prioridade int        `json:"prioridade,omitempty" minimum:"-1000" maximum:"1000" jsonschema:"de -1000 a 1000; desempata regras do mesmo alcance"`
	TipoAjuste string     `json:"tipo_ajuste" jsonschema:"valor (preço unitário fixo) ou percentual (ajuste sobre o preço da tabela; -10 = 10% menor)"`
	Valor      string     `json:"valor" jsonschema:"o preço em reais (tipo valor) ou a porcentagem (tipo percentual)"`
	Ativo      *bool      `json:"ativo,omitempty" jsonschema:"se a regra está ativa; vazio: ativa"`
}

type ExcluirRegraPrecoIn struct {
	TabelaID string `json:"tabela_id" jsonschema:"id (uuid) da tabela de preço (listar_tabelas_preco)"`
	ID       string `json:"id" jsonschema:"id (uuid) da regra (regras_de_preco)"`
}

// addItensAux: opções auxiliares de Itens (MCP-02): unidades, grupos de produtos, tabelas de preço, grades e modelos de etiqueta.
// O mesmo service das rotas HTTP (itens.Service); permissões e conferência de versão (atualizado_em) são as dele.
func addItensAux(b *builder, d Deps) {
	b.em(acesso.IAItens)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_unidades", Description: "Lista as unidades de medida da empresa (UN, CX, KG…) com sigla e a unidade padrão.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[itens.Unidade], error) {
			l, err := d.Itens.ListarUnidades(ctx)
			return ItensOut[itens.Unidade]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_unidade", Description: "Cria (sem id) ou edita uma unidade de medida: nome, sigla e se é a padrão. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarUnidadeIn) (itens.Unidade, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.Unidade{}, err
			}
			return d.Itens.SalvarUnidade(ctx, id, itens.UnidadeInput{Precondicao: in.Precondicao, Nome: in.Nome, Sigla: in.Sigla, Padrao: in.Padrao})
		})
	def(b, &mcp.Tool{Name: "excluir_unidade", Description: "Exclui uma unidade de medida (recusa se produtos usam). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirUnidade(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})

	def(b, &mcp.Tool{Name: "listar_grupos_produtos", Description: "Lista os grupos (categorias) de produtos, com o grupo pai, as regras fiscais e quantos itens há em cada um.", Annotations: ro},
		func(ctx context.Context, in ListarGruposIn) (ItensOut[itens.GrupoProduto], error) {
			l, err := d.Itens.ListarGrupos(ctx, in.Busca)
			return ItensOut[itens.GrupoProduto]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_grupo_produtos", Description: "Cria (sem id) ou edita um grupo de produtos: nome, grupo pai, slug da loja virtual e regras fiscais. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarGrupoIn) (itens.GrupoProduto, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.GrupoProduto{}, err
			}
			return d.Itens.SalvarGrupo(ctx, id, itens.GrupoProdutoInput{Precondicao: in.Precondicao, Nome: in.Nome, PaiID: in.PaiID, Slug: in.Slug, RegrasFiscais: in.RegrasFiscais})
		})
	def(b, &mcp.Tool{Name: "excluir_grupo_produtos", Description: "Exclui um grupo de produtos (os itens do grupo ficam sem grupo e perdem a configuração por grupo). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirGrupo(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})

	def(b, &mcp.Tool{Name: "listar_tabelas_preco", Description: "Lista os valores de venda (tabelas de preço): margem sugerida, forma de utilização, padrão, ativa e as lojas em que vale.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[itens.TabelaPreco], error) {
			l, err := d.Itens.ListarTabelas(ctx)
			return ItensOut[itens.TabelaPreco]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_tabela_preco", Description: "Cria (sem id) ou edita um valor de venda (tabela de preço): nome, margem, forma de utilização, padrão, ativa e lojas. Na criação, base (custo, valor_atual ou fixo) inicializa os preços dos produtos. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarTabelaPrecoIn) (itens.TabelaPreco, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.TabelaPreco{}, err
			}
			return d.Itens.SalvarTabela(ctx, id, itens.TabelaPrecoInput{Precondicao: in.Precondicao, Base: in.Base, ValorFixo: in.ValorFixo, Nome: in.Nome, LucroPct: in.LucroPct, FormaUtilizacao: in.FormaUtilizacao, Padrao: in.Padrao, Ativo: in.Ativo, Lojas: in.Lojas})
		})
	def(b, &mcp.Tool{Name: "excluir_tabela_preco", Description: "Exclui um valor de venda (tabela de preço) e os preços dos produtos nela. Falha se a tabela é a padrão ou se há pedidos que a usam (nesse caso desative-a). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirTabela(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})

	def(b, &mcp.Tool{Name: "listar_grades", Description: "Lista as grades de variações (tamanhos, cores…) com os valores de cada uma.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[itens.Grade], error) {
			l, err := d.Itens.ListarGrades(ctx)
			return ItensOut[itens.Grade]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_grade", Description: "Cria (sem id) ou edita uma grade de variações: nome e valores. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarGradeIn) (itens.Grade, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.Grade{}, err
			}
			return d.Itens.SalvarGrade(ctx, id, itens.GradeInput{Precondicao: in.Precondicao, Nome: in.Nome, Valores: in.Valores})
		})
	def(b, &mcp.Tool{Name: "excluir_grades", Description: "Exclui grades de variações em massa (ids de listar_grades) (1 a 100) e devolve quantas foram excluídas; afetados pode ser menor que o total de ids (id inexistente ou de outra empresa é ignorado). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in ExcluirGradesIn) (AfetadosOut, error) {
			if len(in.IDs) == 0 || len(in.IDs) > 100 {
				return AfetadosOut{}, apperr.InvalidMsg("ids: informe de 1 a 100 grades")
			}
			n, err := d.Itens.ExcluirGrades(ctx, in.IDs)
			return AfetadosOut{Afetados: n}, err
		})

	def(b, &mcp.Tool{Name: "listar_modelos_etiqueta", Description: "Lista os modelos de etiqueta de produto (tamanho, campos e código de barras) salvos pela empresa.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[itens.ModeloEtiqueta], error) {
			l, err := d.Itens.ListarModelos(ctx)
			return ItensOut[itens.ModeloEtiqueta]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_modelo_etiqueta", Description: "Cria (sem id) ou edita um modelo de etiqueta: nome e configuração. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarModeloEtiquetaIn) (itens.ModeloEtiqueta, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.ModeloEtiqueta{}, err
			}
			return d.Itens.SalvarModelo(ctx, id, itens.ModeloEtiquetaInput{Precondicao: in.Precondicao, Nome: in.Nome, Config: in.Config})
		})
	def(b, &mcp.Tool{Name: "excluir_modelo_etiqueta", Description: "Exclui um modelo de etiqueta. Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirModelo(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})

	// MCP-42: cupons, promoções e regras de preço. listar_promocoes, simular_cupom, preco_resolvido e regras_de_preco (leitura) estão em server.go.
	def(b, &mcp.Tool{Name: "listar_cupons", Description: "Lista os cupons de desconto (código, tipo, valor, validade, limite e usos já feitos, situação), com busca por código ou descrição e filtro de situação. Os cupons valem na venda por simular_cupom e no pedido. Requer a permissão itens.promocoes.ver (escopo mcp:read).", Annotations: ro},
		func(ctx context.Context, in ListarCuponsIn) (httpapi.Page[itens.Cupom], error) {
			fl := itens.FiltroCupons{Situacao: in.Situacao}
			fl.Q, fl.Page = in.Q, in.Pagina
			return d.Itens.ListarCupons(ctx, fl)
		}, emModulo(acesso.IAMarketing))
	def(b, &mcp.Tool{Name: "salvar_cupom", Description: "Cria (sem id) ou edita um cupom de desconto: código, tipo (percentual ou valor), valor, pedido mínimo, limite de usos, validade e se está ativo. Altera o preço das próximas vendas que usarem o cupom (os pedidos já feitos não são alterados). Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write (itens.promocoes.criar ou itens.promocoes.editar).", Annotations: escrita},
		func(ctx context.Context, in SalvarCupomIn) (itens.Cupom, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.Cupom{}, err
			}
			return d.Itens.SalvarCupom(ctx, id, itens.CupomInput{Precondicao: in.Precondicao, Codigo: in.Codigo, Descricao: in.Descricao, Tipo: in.Tipo, Valor: in.Valor,
				ValorMinimo: in.ValorMinimo, LimiteUsos: in.LimiteUsos, Inicio: in.Inicio, Fim: in.Fim, Ativo: in.Ativo})
		}, emModulo(acesso.IAMarketing))
	def(b, &mcp.Tool{Name: "excluir_cupom", Description: "Exclui um cupom de desconto, apenas se nunca foi usado (um cupom já usado é mantido; desative-o em salvar_cupom). Sem conferência de versão. Requer escopo mcp:write (itens.promocoes.excluir).", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirCupom(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		}, emModulo(acesso.IAMarketing))

	def(b, &mcp.Tool{Name: "ver_promocao", Description: "Mostra uma promoção de preço (a que vale no pedido, não a de e-mail): tipo, valor, vigência, prioridade, os alvos (produtos ou grupos), as lojas e o resumo do que faz. A lista está em listar_promocoes. Requer a permissão itens.promocoes.ver (escopo mcp:read).", Annotations: ro},
		func(ctx context.Context, in IDIn) (itens.Promocao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return itens.Promocao{}, err
			}
			return d.Itens.ObterPromocao(ctx, id)
		}, emModulo(acesso.IAMarketing))
	def(b, &mcp.Tool{Name: "salvar_promocao", Description: "Cria (sem id) ou edita uma promoção que aplica preço no pedido (percentual, preço fixo, leve N pague M ou combo), com alcance, alvos, lojas, vigência e prioridade. Altera o preço das próximas vendas (os pedidos já feitos não são alterados); confira antes com simular_cupom. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write (itens.promocoes.criar ou itens.promocoes.editar).", Annotations: escrita},
		func(ctx context.Context, in SalvarPromocaoIn) (itens.Promocao, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.Promocao{}, err
			}
			return d.Itens.SalvarPromocao(ctx, id, itens.PromocaoInput{Precondicao: in.Precondicao, Nome: in.Nome, Tipo: in.Tipo, Escopo: in.Escopo, Valor: in.Valor,
				LeveN: in.LeveN, PagueM: in.PagueM, QtdMinima: in.QtdMinima, ValorMinimo: in.ValorMinimo, Inicio: in.Inicio, Fim: in.Fim, Prioridade: in.Prioridade,
				Destaque: in.Destaque, Ativo: in.Ativo, Alvos: in.Alvos, Lojas: in.Lojas})
		}, emModulo(acesso.IAMarketing))
	def(b, &mcp.Tool{Name: "excluir_promocao", Description: "Exclui uma promoção de preço; as próximas vendas deixam de recebê-la e os pedidos já salvos não são alterados. Para apenas deixar de aplicar, use salvar_promocao com ativo falso. Sem conferência de versão. Requer escopo mcp:write (itens.promocoes.excluir).", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirPromocao(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		}, emModulo(acesso.IAMarketing))

	def(b, &mcp.Tool{Name: "salvar_regra_preco", Description: "Cria (sem id) ou edita uma regra de preço de uma tabela de preço: alcance (item, variação, categoria, marca ou geral), cliente, quantidade mínima, vigência, prioridade e o preço (fixo ou ajuste em %). Altera o preço resolvido das próximas vendas (confira com preco_resolvido); as regras da tabela estão em regras_de_preco. Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write (itens.auxiliares.criar ou itens.auxiliares.editar).", Annotations: escrita},
		func(ctx context.Context, in SalvarRegraPrecoIn) (itens.RegraPreco, error) {
			tabela, err := uid(in.TabelaID, "tabela_id")
			if err != nil {
				return itens.RegraPreco{}, err
			}
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.RegraPreco{}, err
			}
			return d.Itens.SalvarRegraPreco(ctx, tabela, id, itens.RegraPrecoInput{Precondicao: in.Precondicao, Escopo: in.Escopo, ItemID: in.ItemID, GrupoID: in.GrupoID, Marca: in.Marca,
				ClienteID: in.ClienteID, QtdMinima: in.QtdMinima, Inicio: in.Inicio, Fim: in.Fim, Prioridade: in.Prioridade, TipoAjuste: in.TipoAjuste, Valor: in.Valor, Ativo: in.Ativo})
		})
	def(b, &mcp.Tool{Name: "excluir_regra_preco", Description: "Exclui uma regra de preço de uma tabela de preço; as próximas vendas voltam ao preço da tabela ou de outra regra que valha. Sem conferência de versão. Requer escopo mcp:write (itens.auxiliares.excluir).", Annotations: destrutiva},
		func(ctx context.Context, in ExcluirRegraPrecoIn) (ExcluidoOut, error) {
			tabela, err := uid(in.TabelaID, "tabela_id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Itens.ExcluirRegraPreco(ctx, tabela, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})
}
