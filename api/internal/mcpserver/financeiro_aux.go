package mcpserver

import (
	"cmp"
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
)

// MCP-05: opções auxiliares do Financeiro (plano de contas, categorias da DRE, contas bancárias, situações, formas de pagamento,
// tabelas de rateio, modelos de e-mail, configurações e numeração). Todas chamam o mesmo financeiro.Service das rotas HTTP:
// permissões, conferência de versão e as recusas de «em uso» são as dele.

type ListarPlanoContasIn struct {
	Movimentacao string `json:"movimentacao,omitempty" jsonschema:"só um ramo: pagamento ou recebimento; vazio = os dois"`
}

type SalvarContaPlanoIn struct {
	edicao.Precondicao
	ID         string `json:"id,omitempty" jsonschema:"id (uuid) da conta a editar (só renomeia ou inativa); vazio = criar uma nova"`
	ContaMaeID string `json:"conta_mae_id,omitempty" jsonschema:"só na criação: id da conta mãe (nível 2) onde a nova conta fica (listar_plano_contas)"`
	Nome       string `json:"nome" jsonschema:"nome da conta (até 80 caracteres)"`
	Ativo      *bool  `json:"ativo,omitempty" jsonschema:"se recebe lançamentos; vazio = ativa"`
}

type SalvarCategoriaDREIn struct {
	edicao.Precondicao
	ID       string      `json:"id,omitempty" jsonschema:"id (uuid) da categoria a editar; vazio = criar uma nova"`
	ParentID string      `json:"parent_id,omitempty" jsonschema:"id (uuid) do grupo (linha principal) a que a linha pertence; vazio = linha principal"`
	Nome     string      `json:"nome" jsonschema:"nome da categoria (até 80 caracteres)"`
	Tipo     string      `json:"tipo" jsonschema:"receita (soma), despesa (subtrai) ou totalizador (acumula as linhas acima)"`
	Ativo    *bool       `json:"ativo,omitempty" jsonschema:"vazio = ativa"`
	ContaIDs []uuid.UUID `json:"conta_ids,omitempty" maxItems:"1000" jsonschema:"ids das contas do plano de contas somadas nesta linha; a lista substitui as ligadas hoje, e uma conta só fica em uma categoria"`
}

// OrdenarFinanceiroIn: a lista inteira, na nova ordem, com a posição e a versão carregadas para recusar se a lista mudou.
type OrdenarFinanceiroIn struct {
	IDs     []uuid.UUID          `json:"ids" maxItems:"1000" jsonschema:"ids de todos os itens, na nova ordem (a lista que a ferramenta listar_ devolve)"`
	Ordens  map[string]int       `json:"ordens,omitempty" jsonschema:"opcional: mapa id -> campo ordem lido, para recusar se a lista mudou depois da leitura"`
	Versoes map[string]time.Time `json:"versoes,omitempty" jsonschema:"opcional: mapa id -> atualizado_em lido, para recusar se a lista mudou depois da leitura"`
}

type ListarContasBancariasIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"só as contas disponíveis nesta loja (uuid); vazio = todas"`
}

type SalvarContaBancariaIn struct {
	ID    string                        `json:"id,omitempty" jsonschema:"id (uuid) da conta a editar; vazio = criar uma nova"`
	Conta financeiro.ContaBancariaInput `json:"conta" jsonschema:"os dados da conta bancária (na edição substitui tudo). Em conta.versao, envie o atualizado_em lido em ver_conta_bancaria para recusar alteração sobre uma conta que mudou"`
}

type SalvarSituacaoFinanceiroIn struct {
	edicao.Precondicao
	ID               string      `json:"id,omitempty" jsonschema:"id (uuid) da situação a editar; vazio = criar uma nova. Na edição, o campo não enviado continua como está"`
	Nome             string      `json:"nome" jsonschema:"nome da situação (até 40 caracteres)"`
	Cor              string      `json:"cor" jsonschema:"cinza, azul, verde, amarelo, laranja, vermelho ou roxo"`
	Quitado          *bool       `json:"quitado,omitempty" jsonschema:"conta como pago ou recebido nos cartões e no fluxo de caixa (na criação, o padrão é não)"`
	Padrao           *bool       `json:"padrao,omitempty" jsonschema:"torna esta a situação sugerida em todo lançamento novo (entre as pendentes) ou a usada quando uma baixa quita (entre as quitadas)"`
	PermiteEdicao    *bool       `json:"permite_edicao,omitempty" jsonschema:"se falso, o lançamento fica travado nesta situação (na criação, o padrão é editável)"`
	ExibirListagem   *bool       `json:"exibir_listagem,omitempty" jsonschema:"se falso, os lançamentos nesta situação somem da lista (na criação, o padrão é aparecer)"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados,omitempty" maxItems:"1000" jsonschema:"ids dos grupos de usuários que não podem trocar a situação de um lançamento que esteja nela; lista vazia libera todos"`
}

// entradaSituacaoFinanceiro é o que o service grava; atual nil = situação nova (valem os padrões dele).
func entradaSituacaoFinanceiro(in SalvarSituacaoFinanceiroIn, atual *financeiro.FinSituacao) financeiro.FinSituacaoInput {
	var out financeiro.FinSituacaoInput
	if atual != nil {
		a := *atual
		out = financeiro.FinSituacaoInput{Quitado: a.Quitado, Padrao: a.Padrao, PermiteEdicao: &a.PermiteEdicao,
			ExibirListagem: &a.ExibirListagem, GruposBloqueados: a.GruposBloqueados}
		out.Versao = &a.AtualizadoEm
	}
	out.Versao = cmp.Or(in.Versao, out.Versao)
	out.Nome, out.Cor = in.Nome, in.Cor
	out.PermiteEdicao = cmp.Or(in.PermiteEdicao, out.PermiteEdicao)
	out.ExibirListagem = cmp.Or(in.ExibirListagem, out.ExibirListagem)
	veio(&out.Quitado, in.Quitado)
	veio(&out.Padrao, in.Padrao)
	if in.GruposBloqueados != nil {
		out.GruposBloqueados = in.GruposBloqueados
	}
	return out
}

type SalvarFormaFinanceiroIn struct {
	ID    string                            `json:"id,omitempty" jsonschema:"id (uuid) da forma a editar; vazio = criar uma nova"`
	Forma financeiro.FinFormaPagamentoInput `json:"forma" jsonschema:"os dados da forma de pagamento (conta, parcelas, taxas, modalidade); na edição substitui tudo. Em forma.versao, envie o atualizado_em lido em listar_formas_financeiro"`
}

type SalvarTabelaRateioIn struct {
	ID     string                       `json:"id,omitempty" jsonschema:"id (uuid) da tabela a editar; vazio = criar uma nova"`
	Tabela financeiro.TabelaRateioInput `json:"tabela" jsonschema:"nome, disponibilidade e as linhas do rateio (a soma dos percentuais fecha em 100); na edição substitui tudo. Em tabela.versao, envie o atualizado_em lido em listar_tabelas_rateio"`
}

type SalvarModeloEmailFinanceiroIn struct {
	edicao.Precondicao
	Modelo  string `json:"modelo" jsonschema:"boleto, link_pagamento ou pix" mcpenum:"boleto,link_pagamento,pix"`
	Assunto string `json:"assunto" jsonschema:"assunto do e-mail (até 200 caracteres)"`
	Corpo   string `json:"corpo" jsonschema:"texto do e-mail; variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [link] e, no modelo pix, [pix]"`
}

type SalvarConfigFinanceiroIn struct {
	edicao.Precondicao
	Config financeiro.ConfigFinanceiro `json:"config" jsonschema:"as configurações financeiras completas (o que obter_config_financeiro devolve); a gravação substitui tudo"`
}

type SalvarNumeracaoFinanceiroIn struct {
	edicao.Precondicao
	Lancamentos int64 `json:"lancamentos" minimum:"0" jsonschema:"último número de lançamento usado na loja da chave (pagar e receber compartilham; o próximo é este mais um)"`
}

// excluirFin adapta uma exclusão por id do financeiro.Service ao excluirAux comum (vendas_aux.go).
func excluirFin(excluir func(ctx context.Context, id uuid.UUID) error) func(context.Context, IDIn) (ExcluidoOut, error) {
	return func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
		return excluirAux(in.ID, func(id uuid.UUID) error { return excluir(ctx, id) })
	}
}

func addFinanceiroAux(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	f := d.Financeiro

	// Plano de contas
	def(b, &mcp.Tool{Name: "listar_plano_contas", Description: "Plano de contas do Financeiro, ordenado pela classificação (1, 1.1, 1.1.3…): ramos (nível 1), contas mãe (nível 2) e contas que recebem lançamentos (nível 3), com a categoria da DRE, se está ativa, se é de fábrica e quantos lançamentos, rateios e contas fixas usam cada uma.", Annotations: ro},
		func(ctx context.Context, in ListarPlanoContasIn) (ItensOut[financeiro.FinPlanoConta], error) {
			l, err := f.ListarPlanoContas(ctx, in.Movimentacao)
			return ItensOut[financeiro.FinPlanoConta]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_conta_plano", Description: "Cria (sem id) uma conta do plano de contas abaixo de uma conta mãe (conta_mae_id), ou edita uma existente (só renomeia ou inativa). Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarContaPlanoIn) (financeiro.FinPlanoConta, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.FinPlanoConta{}, err
			}
			mae, err := uidPonteiro(in.ContaMaeID, "conta_mae_id")
			if err != nil {
				return financeiro.FinPlanoConta{}, err
			}
			return f.SalvarPlanoConta(ctx, id, financeiro.FinPlanoContaInput{Precondicao: in.Precondicao, ContaMaeID: mae, Nome: in.Nome, Ativo: in.Ativo})
		})
	def(b, &mcp.Tool{Name: "excluir_conta_plano", Description: "Exclui uma conta do plano de contas (recusa as de fábrica, as que não são do último nível e as que têm lançamentos, rateios ou contas fixas: inative em vez de excluir). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirPlanoConta))

	// Categorias da DRE
	def(b, &mcp.Tool{Name: "listar_categorias_dre", Description: "Categorias da DRE gerencial (grupos e linhas), na ordem da tela, com as contas do plano ligadas a cada uma, o campo ordem e atualizado_em (para ordenar_categorias_dre).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[financeiro.FinCategoriaDRE], error) {
			l, err := f.ListarCategoriasDRE(ctx)
			return ItensOut[financeiro.FinCategoriaDRE]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_categoria_dre", Description: "Cria (sem id) ou edita uma categoria da DRE e as contas do plano ligadas a ela (conta_ids substitui as de hoje). Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarCategoriaDREIn) (financeiro.FinCategoriaDRE, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.FinCategoriaDRE{}, err
			}
			pai, err := uidPonteiro(in.ParentID, "parent_id")
			if err != nil {
				return financeiro.FinCategoriaDRE{}, err
			}
			return f.SalvarCategoriaDRE(ctx, id, financeiro.FinCategoriaDREInput{Precondicao: in.Precondicao, ParentID: pai, Nome: in.Nome, Tipo: in.Tipo, Ativo: in.Ativo, ContaIDs: in.ContaIDs})
		})
	def(b, &mcp.Tool{Name: "excluir_categoria_dre", Description: "Exclui uma categoria da DRE (recusa as que o sistema usa para lançar sozinho, os grupos com linhas dentro e as que ainda têm contas do plano ligadas: desvincule antes). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirCategoriaDRE))
	def(b, &mcp.Tool{Name: "ordenar_categorias_dre", Description: "Define a ordem das categorias da DRE: envie os ids de todas (grupos e linhas), na nova ordem. Para recusar se a lista mudou depois da leitura, envie ordens (id -> ordem) e versoes (id -> atualizado_em) lidos em listar_categorias_dre. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in OrdenarFinanceiroIn) (ItensOut[financeiro.FinCategoriaDRE], error) {
			l, err := f.OrdenarCategoriasDRE(ctx, in.IDs, edicao.PrecondicaoColecao{Ordens: in.Ordens, Versoes: in.Versoes})
			return ItensOut[financeiro.FinCategoriaDRE]{Itens: l}, err
		})

	// Contas bancárias
	def(b, &mcp.Tool{Name: "listar_contas_bancarias", Description: "Contas bancárias da empresa com saldo, regras de conciliação, chave Pix (mascarada para quem não vê as opções auxiliares) e lojas, mais os cartões de resumo: saldo total, ativas, integradas e conciliações pendentes.", Annotations: ro},
		func(ctx context.Context, in ListarContasBancariasIn) (financeiro.ContasBancarias, error) {
			return f.ListarContasBancarias(ctx, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "ver_conta_bancaria", Description: "Uma conta bancária com saldo, regras de conciliação e lojas; use o atualizado_em como versao ao editar.", Annotations: ro},
		func(ctx context.Context, in IDIn) (financeiro.ContaBancaria, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ContaBancaria{}, err
			}
			return f.ObterContaBancaria(ctx, id)
		})
	def(b, &mcp.Tool{Name: "salvar_conta_bancaria", Description: "Cria (sem id) ou edita uma conta bancária (nome, banco, chave Pix, saldo inicial, regras de conciliação, lojas). A chave Pix e o saldo inicial definem para onde e quanto o dinheiro conta, por isso o pedido espera a aprovação de uma pessoa. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarContaBancariaIn) (financeiro.ContaBancaria, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.ContaBancaria{}, err
			}
			return f.SalvarContaBancaria(ctx, id, in.Conta)
		})
	def(b, &mcp.Tool{Name: "excluir_conta_bancaria", Description: "Exclui uma conta bancária (recusa a que tem lançamentos, baixas, extratos, formas de pagamento ou contas fixas ligados: inative em vez de excluir). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirContaBancaria))

	// Situações do lançamento
	def(b, &mcp.Tool{Name: "listar_situacoes_financeiro", Description: "Situações dos lançamentos (contas a pagar e a receber), na ordem da tela, com a cor, se contam como quitadas, a padrão, os grupos bloqueados e quantos lançamentos usam cada uma.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[financeiro.FinSituacao], error) {
			l, err := f.ListarSituacoes(ctx)
			return ItensOut[financeiro.FinSituacao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_situacao_financeiro", Description: "Cria (sem id) ou edita uma situação de lançamento: nome, cor, se quita, padrão, se trava a edição e se aparece na lista. Na edição, o campo não enviado continua como está; envie versao (atualizado_em) para recusar alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarSituacaoFinanceiroIn) (financeiro.FinSituacao, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.FinSituacao{}, err
			}
			atual, err := gravada(id, func() ([]financeiro.FinSituacao, error) { return f.ListarSituacoes(ctx) },
				func(s financeiro.FinSituacao) bool { return s.ID == id })
			if err != nil {
				return financeiro.FinSituacao{}, err
			}
			return f.SalvarSituacao(ctx, id, entradaSituacaoFinanceiro(in, atual))
		})
	def(b, &mcp.Tool{Name: "excluir_situacao_financeiro", Description: "Exclui uma situação de lançamento (recusa as de fábrica, a padrão e as que têm lançamentos). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirSituacao))
	def(b, &mcp.Tool{Name: "ordenar_situacoes_financeiro", Description: "Define a ordem das situações de lançamento: envie os ids de todas, na nova ordem. Para recusar se a lista mudou depois da leitura, envie ordens e versoes lidos em listar_situacoes_financeiro. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in OrdenarFinanceiroIn) (ItensOut[financeiro.FinSituacao], error) {
			l, err := f.OrdenarSituacoes(ctx, in.IDs, edicao.PrecondicaoColecao{Ordens: in.Ordens, Versoes: in.Versoes})
			return ItensOut[financeiro.FinSituacao]{Itens: l}, err
		})

	// Formas de pagamento
	def(b, &mcp.Tool{Name: "listar_formas_financeiro", Description: "Formas de pagamento completas: modalidade, conta bancária, onde estão disponíveis, confirmação automática, parcelas, taxas, juros e multa, e quantos lançamentos usam cada uma.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[financeiro.FinFormaPagamento], error) {
			l, err := f.ListarFormas(ctx)
			return ItensOut[financeiro.FinFormaPagamento]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_forma_financeiro", Description: "Cria (sem id) ou edita uma forma de pagamento. Com confirmacao_automatica = sempre, o lançamento já nasce baixado na conta da forma. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarFormaFinanceiroIn) (financeiro.FinFormaPagamento, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.FinFormaPagamento{}, err
			}
			return f.SalvarForma(ctx, id, in.Forma)
		})
	def(b, &mcp.Tool{Name: "excluir_forma_financeiro", Description: "Exclui uma forma de pagamento (recusa a que tem parcelas, lançamentos, baixas ou contas fixas: desative em vez de excluir). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirForma))

	// Tabelas de rateio
	def(b, &mcp.Tool{Name: "listar_tabelas_rateio", Description: "Tabelas de rateio (divisão de um lançamento entre contas do plano e centros de custo), com as linhas e os percentuais.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[financeiro.TabelaRateio], error) {
			l, err := f.ListarTabelasRateio(ctx)
			return ItensOut[financeiro.TabelaRateio]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_tabela_rateio", Description: "Cria (sem id) ou edita uma tabela de rateio; os percentuais das linhas precisam fechar em 100. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarTabelaRateioIn) (financeiro.TabelaRateio, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.TabelaRateio{}, err
			}
			return f.SalvarTabelaRateio(ctx, id, in.Tabela)
		})
	def(b, &mcp.Tool{Name: "excluir_tabela_rateio", Description: "Exclui uma tabela de rateio. Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirTabelaRateio))

	// Modelos de e-mail, configurações e numeração
	def(b, &mcp.Tool{Name: "listar_modelos_email_financeiro", Description: "Modelos de e-mail do Financeiro (boleto, link de pagamento e Pix): assunto, corpo e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[financeiro.FinModeloEmail], error) {
			l, err := f.ListarModelosEmail(ctx)
			return ItensOut[financeiro.FinModeloEmail]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_modelo_email_financeiro", Description: "Edita o modelo de e-mail de boleto, link_pagamento ou pix (assunto e corpo). Envie versao (atualizado_em) para recusar alteração sobre um modelo que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarModeloEmailFinanceiroIn) (financeiro.FinModeloEmail, error) {
			return f.SalvarModeloEmail(ctx, in.Modelo, financeiro.FinModeloEmailInput{Precondicao: in.Precondicao, Assunto: in.Assunto, Corpo: in.Corpo})
		})
	def(b, &mcp.Tool{Name: "obter_config_financeiro", Description: "Configurações financeiras da empresa (hoje, o texto padrão impresso nas faturas) e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (financeiro.ConfigFinanceiro, error) {
			return f.ObterConfig(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_config_financeiro", Description: "Salva as configurações financeiras (substitui tudo: parta do que obter_config_financeiro devolve). Envie versao (atualizado_em) para recusar alteração sobre uma configuração que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarConfigFinanceiroIn) (financeiro.ConfigFinanceiro, error) {
			return f.SalvarConfig(ctx, in.Config, in.Versao)
		})
	def(b, &mcp.Tool{Name: "obter_numeracao_financeiro", Description: "Último número usado nos lançamentos (contas a pagar e a receber compartilham) na loja da chave, e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (financeiro.FinNumeracao, error) {
			return f.ObterNumeracao(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_numeracao_financeiro", Description: "Define o último número usado nos lançamentos da loja da chave (o próximo é este mais um; não pode andar para trás de um número já usado). Envie versao (atualizado_em) para recusar alteração sobre uma numeração que mudou. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarNumeracaoFinanceiroIn) (financeiro.FinNumeracao, error) {
			return f.SalvarNumeracao(ctx, financeiro.FinNumeracao{Precondicao: in.Precondicao, Lancamentos: in.Lancamentos})
		})
}
