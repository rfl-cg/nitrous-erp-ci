package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/relatorios/agendados"
)

type ListarRelatoriosOut struct {
	Relatorios []relatorios.RelatorioInfo `json:"relatorios"`
}

type GerarRelatorioIn struct {
	ID      string            `json:"id" jsonschema:"id (uuid) do relatório, como em listar_relatorios (ex.: clientes)"`
	Filtros map[string]string `json:"filtros,omitempty" jsonschema:"filtros do relatório por id (ex.: tipo, cidade, de, ate; no relatório estoque, posicao_em=AAAA-MM-DD dá o saldo e o custo no fim daquele dia); filtro que o relatório não aceita dá erro"`
	Colunas []string          `json:"colunas,omitempty" maxItems:"100" jsonschema:"ids das colunas desejadas (padrão: as marcadas por padrão)"`
	OrdenarIn
	Pagina int `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPag int `json:"por_pagina,omitempty" jsonschema:"linhas por página (padrão 25, máximo 500)"`
}

func addRelatorios(b *builder, d Deps) {
	b.em(acesso.IARelatorios)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_relatorios", Description: "Lista os relatórios que o usuário pode gerar, com grupo, filtros aceitos e colunas de cada um.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ListarRelatoriosOut, error) {
			l, err := d.Relatorios.Catalogo(ctx)
			return ListarRelatoriosOut{Relatorios: l}, err
		})
	def(b, &mcp.Tool{Name: "gerar_relatorio", Description: "Gera um relatório (JSON paginado): cartões de resumo e as linhas nas colunas pedidas. Consulte filtros e colunas em listar_relatorios; ordenar é o id da coluna. Custo, lucro e margem só são retornados a quem tem permissão.", Annotations: ro},
		func(ctx context.Context, in GerarRelatorioIn) (relatorios.RelatorioResultado, error) {
			return d.Relatorios.Gerar(ctx, in.ID, relatorios.Pedido{Filtros: in.Filtros, Colunas: in.Colunas, Sort: in.Ordenar, Order: in.Ordem, Page: in.Pagina, PerPage: in.PorPag})
		})
	def(b, &mcp.Tool{Name: "conta_da_venda", Description: "Conta da venda: a destinação do valor de uma venda (receita, custo, impostos da loja, comissão, taxas de pagamento) e a margem, no total e por item. Exige ver custos; é o mesmo cálculo do relatório Margem por pedido (gerar_relatorio id=sobra).", Annotations: ro},
		func(ctx context.Context, in struct {
			PedidoID string `json:"pedido_id" jsonschema:"id (uuid) da venda"`
		}) (relatorios.ContaVenda, error) {
			id, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return relatorios.ContaVenda{}, err
			}
			return d.Relatorios.ContaDaVenda(ctx, id)
		})
	def(b, &mcp.Tool{Name: "aliquotas_loja", Description: "Devolve as alíquotas de imposto de uma loja (percentual de cada imposto e a data da última alteração), as mesmas que entram na estimativa da margem em conta_da_venda e simular_conta_item. Somente leitura: as alíquotas são alteradas pela tela. Exige config.lojas ou relatorios.custos.ver.", Annotations: ro},
		func(ctx context.Context, in AliquotasLojaIn) (relatorios.AliquotasLoja, error) {
			id, err := uid(in.LojaID, "loja_id")
			if err != nil {
				return relatorios.AliquotasLoja{}, err
			}
			return d.Relatorios.Aliquotas(ctx, id)
		})
	def(b, &mcp.Tool{Name: "simular_conta_item", Description: "Conta da venda de um item a um preço, antes de existir o pedido: deduções do preço (alíquotas da loja, comissão ou um perfil salvo), a margem em reais, o mínimo sem prejuízo e o preço que entrega uma margem desejada. Exige ver custos; é a mesma conta da Conta da venda.", Annotations: ro},
		func(ctx context.Context, in relatorios.SimulacaoEntrada) (relatorios.SimulacaoConta, error) {
			return d.Relatorios.SimularItem(ctx, in)
		})
	def(b, &mcp.Tool{Name: "aging_financeiro", Description: "Aging das contas a receber ou a pagar: o saldo em aberto por faixa de dias (padrão 0–30, 31–60, 61–90, 91–120 e acima de 120, mais «A vencer»), por vencimento ou por emissão, com o total de cada faixa, a porcentagem do total, o maior atraso (em dias, da empresa e de cada cliente) e o ranking dos maiores clientes (ou fornecedores), do maior saldo para o menor. No a receber traz o atraso médio histórico de pagamento de cada cliente (últimos 12 meses). Na baixa parcial, considera apenas o saldo em aberto. Exige relatorios.financeiro.ver e a permissão de ver o lado pedido; respeita as lojas do usuário. Para a lista completa, use gerar_relatorio com id aging-a-receber ou aging-a-pagar.", Annotations: ro},
		func(ctx context.Context, in AgingFinanceiroIn) (relatorios.AgingResultado, error) {
			return d.Relatorios.Aging(ctx, relatorios.AgingEntrada{Lado: in.Lado, DataBase: in.DataBase, Criterio: in.Criterio, Faixas: in.Faixas, LojaID: in.LojaID, PessoaID: in.PessoaID, PlanoContaID: in.PlanoContaID, Limite: in.Limite})
		}, emModulo(acesso.IAFinanceiro))
	def(b, &mcp.Tool{Name: "analise_despesas", Description: "Análise das despesas (contas a pagar), na mesma base da DRE: Pareto 80/20 por plano de contas, fornecedor ou centro de custo; gastos recorrentes (mesmo fornecedor, valor ±10% em ao menos 3 dos últimos 6 meses, com média mensal e próxima data); e lançamentos fora do padrão (acima da média da conta mais 2 desvios em 12 meses). Apenas as lojas permitidas ao usuário. São os relatórios despesas-pareto, despesas-recorrentes e despesas-fora-do-padrao juntos.", Annotations: ro},
		func(ctx context.Context, in struct {
			LojaID  string `json:"loja_id,omitempty" jsonschema:"id da loja ou todas (padrão: a loja atual)"`
			De      string `json:"de,omitempty" jsonschema:"início do período AAAA-MM-DD (padrão: início do mês de ate)"`
			Ate     string `json:"ate,omitempty" jsonschema:"fim do período AAAA-MM-DD (padrão: hoje); também é a referência dos 6 meses das recorrentes"`
			Base    string `json:"base,omitempty" jsonschema:"caixa (data da baixa, padrão) ou competencia, como na DRE"`
			Agrupar string `json:"agrupar,omitempty" jsonschema:"Pareto por plano (padrão), fornecedor ou centro"`
		}) (relatorios.AnaliseDespesas, error) {
			return d.Relatorios.AnaliseDespesas(ctx, relatorios.AnaliseDespesasPedido{LojaID: in.LojaID, De: in.De, Ate: in.Ate, Base: in.Base, Agrupar: in.Agrupar})
		}, emModulo(acesso.IAFinanceiro))
	addGiroEstoque(b, d)
	addProjecoes(b, d)
	addRelatoriosPersonalizados(b, d)
	addCarteira(b, d)
	if d.RelAgendados != nil {
		def(b, &mcp.Tool{Name: "listar_agendamentos_relatorio", Description: "Lista os envios agendados de relatórios por e-mail do dono da chave (REL-01): nome, o que envia (relatório, personalizado ou Painel), formato, frequência e hora (Brasília), destinatários, o próximo envio e o estado do último (ok, parcial, falha, pausado, perdido), com o motivo quando pausado. Somente leitura: agendar e pausar são feitos na tela, por um usuário.", Annotations: ro},
			func(ctx context.Context, _ struct{}) (agendados.RelAgendamentoLista, error) {
				return d.RelAgendados.Listar(ctx)
			})
		def(b, &mcp.Tool{Name: "obter_agendamento_relatorio", Description: "Devolve um envio agendado de relatório por e-mail do dono da chave: nome, o que envia, formato, frequência e hora (Brasília), destinatários, o próximo envio e o estado do último, com o motivo quando pausado. A lista fica em listar_agendamentos_relatorio. Somente leitura: agendar, pausar e enviar imediatamente são feitos na tela, por um usuário.", Annotations: ro},
			func(ctx context.Context, in AgendamentoRelatorioIn) (agendados.RelAgendamento, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return agendados.RelAgendamento{}, err
				}
				return d.RelAgendados.Obter(ctx, id)
			})
		def(b, &mcp.Tool{Name: "historico_agendamento_relatorio", Description: "Devolve o histórico de envios de um agendamento de relatório, com as falhas e o motivo de cada uma: data de execução, quantidade de linhas, destinatários e estado. Use para identificar por que um envio foi pausado ou falhou. Somente leitura; o agendamento vem de listar_agendamentos_relatorio.", Annotations: ro},
			func(ctx context.Context, in AgendamentoRelatorioIn) (agendados.RelExecucaoLista, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return agendados.RelExecucaoLista{}, err
				}
				return d.RelAgendados.Execucoes(ctx, id)
			})
		def(b, &mcp.Tool{Name: "opcoes_agendamento_relatorio", Description: "Devolve quem pode receber um relatório agendado (usuários ativos da empresa) e o e-mail do contador cadastrado. Use para conferir os destinatários possíveis; o agendamento em si é feito na tela. Exige acesso a pelo menos um relatório.", Annotations: ro},
			func(ctx context.Context, _ struct{}) (agendados.RelAgendamentoOpcoes, error) {
				return d.RelAgendados.Opcoes(ctx)
			})
	}
}

type AliquotasLojaIn struct {
	LojaID string `json:"loja_id" jsonschema:"id (uuid) da loja, como em listar_lojas"`
}

type AgendamentoRelatorioIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do agendamento, como em listar_agendamentos_relatorio"`
}

type AgingFinanceiroIn struct {
	Lado         string `json:"lado" jsonschema:"receber ou pagar"`
	DataBase     string `json:"data_base,omitempty" jsonschema:"data de referência AAAA-MM-DD (padrão hoje); no passado, o saldo é refeito pelas baixas até a data"`
	Criterio     string `json:"criterio,omitempty" jsonschema:"vencimento (padrão) ou emissao (data de competência)"`
	Faixas       string `json:"faixas,omitempty" jsonschema:"quatro limites crescentes em dias, ex.: 30,60,90,120 (padrão)"`
	LojaID       string `json:"loja_id,omitempty" jsonschema:"id da loja ou todas (padrão: todas as lojas do usuário)"`
	PessoaID     string `json:"pessoa_id,omitempty" jsonschema:"id do cliente (lado receber) ou do fornecedor (lado pagar)"`
	PlanoContaID string `json:"plano_conta_id,omitempty" jsonschema:"id da conta do plano de contas (categoria, com as filhas)"`
	Limite       int    `json:"limite,omitempty" jsonschema:"quantidade de clientes ou fornecedores retornados, do maior saldo para o menor (padrão 20, máximo 500)"`
}

type GerarPersonalizadoIn struct {
	ID     string `json:"id" jsonschema:"id (uuid) do relatório personalizado, como em listar_relatorios_personalizados"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPag int    `json:"por_pagina,omitempty" jsonschema:"linhas por página (padrão 100, máximo 500)"`
}

type PersonalizadoIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do relatório personalizado, como em listar_relatorios_personalizados"`
}

type PreviaPersonalizadoIn struct {
	Nome      string                      `json:"nome" jsonschema:"nome do relatório (até 80 caracteres); apenas dá título à prévia, nada é salvo"`
	Definicao relatorios.DefPersonalizado `json:"definicao" jsonschema:"fonte, colunas, filtros, agrupar, agregacoes, formulas, pivot, total_geral e ordenação; consulte listar_fontes_relatorio_personalizado"`
	Pagina    int                         `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPag    int                         `json:"por_pagina,omitempty" jsonschema:"linhas por página (padrão 100, máximo 500)"`
}

type SalvarPersonalizadoIn struct {
	ID           string                      `json:"id,omitempty" jsonschema:"id (uuid) de um relatório seu para alterar; vazio cria um novo"`
	Nome         string                      `json:"nome" jsonschema:"nome do relatório (até 80 caracteres, único entre os seus)"`
	Visibilidade string                      `json:"visibilidade" jsonschema:"eu (apenas o dono), todos (quem tem acesso à fonte) ou grupos"`
	Grupos       []string                    `json:"grupos,omitempty" maxItems:"1000" jsonschema:"ids dos grupos de acesso, quando visibilidade=grupos"`
	Definicao    relatorios.DefPersonalizado `json:"definicao" jsonschema:"fonte, colunas, filtros, agrupar, agregacoes, formulas, pivot (meses como colunas), total_geral e ordenação; consulte listar_fontes_relatorio_personalizado"`
}

// GruposCompartilharOut embrulha a lista de grupos (a lista solta não é um objeto JSON).
type GruposCompartilharOut struct {
	Grupos []relatorios.GrupoCompartilhar `json:"grupos"`
}

func addRelatoriosPersonalizados(b *builder, d Deps) {
	b.em(acesso.IARelatorios)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_fontes_relatorio_personalizado", Description: "Fontes (relatórios do catálogo), colunas e filtros disponíveis para montar um relatório personalizado. Colunas de custo vêm marcadas como bloqueadas sem a permissão de custos.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (struct {
			Fontes []relatorios.FontePersonalizada `json:"fontes"`
		}, error) {
			l, err := d.Relatorios.Fontes(ctx)
			return struct {
				Fontes []relatorios.FontePersonalizada `json:"fontes"`
			}{l}, err
		})
	def(b, &mcp.Tool{Name: "listar_relatorios_personalizados", Description: "Lista os relatórios personalizados salvos que o usuário pode abrir (os dele e os compartilhados com ele).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (struct {
			Relatorios []relatorios.RelatorioPersonalizado `json:"relatorios"`
		}, error) {
			l, err := d.Relatorios.ListarPersonalizados(ctx)
			return struct {
				Relatorios []relatorios.RelatorioPersonalizado `json:"relatorios"`
			}{l}, err
		})
	def(b, &mcp.Tool{Name: "gerar_relatorio_personalizado", Description: "Abre um relatório personalizado salvo: executa a fonte com as permissões do usuário (custo, lucro e margem apenas com relatorios.custos.ver; as colunas bloqueadas são omitidas e listadas em colunas_ocultas) e devolve as linhas, subtotais, total e o gráfico.", Annotations: ro},
		func(ctx context.Context, in GerarPersonalizadoIn) (relatorios.ResultadoPersonalizado, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return relatorios.ResultadoPersonalizado{}, err
			}
			return d.Relatorios.GerarPersonalizado(ctx, id, in.Pagina, in.PorPag)
		})
	def(b, &mcp.Tool{Name: "obter_relatorio_personalizado", Description: "Devolve a receita de um relatório personalizado que o usuário pode abrir: nome, dono, visibilidade (eu, todos ou grupos) e a definição (fonte, colunas, filtros, agrupamento, fórmulas e pivot). Não executa o relatório: para as linhas, use gerar_relatorio_personalizado.", Annotations: ro},
		func(ctx context.Context, in PersonalizadoIDIn) (relatorios.RelatorioPersonalizado, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return relatorios.RelatorioPersonalizado{}, err
			}
			return d.Relatorios.ObterPersonalizado(ctx, id)
		})
	def(b, &mcp.Tool{Name: "grupos_compartilhar_relatorio", Description: "Devolve os grupos de acesso da empresa (id e nome) em que um relatório personalizado pode ser compartilhado. O acesso aos dados continua definido pela fonte do relatório: compartilhar não libera o que o grupo não vê.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (GruposCompartilharOut, error) {
			l, err := d.Relatorios.GruposParaCompartilhar(ctx)
			return GruposCompartilharOut{Grupos: l}, err
		})
	def(b, &mcp.Tool{Name: "previa_relatorio_personalizado", Description: "Calcula a prévia de uma receita de relatório personalizado que ainda não foi salva e devolve as linhas, subtotais, total e gráfico, como gerar_relatorio_personalizado. Apenas calcula: nada é salvo (para salvar, use salvar_relatorio_personalizado). Executa com as permissões do usuário; colunas de custo são omitidas sem relatorios.custos.ver.", Annotations: ro},
		func(ctx context.Context, in PreviaPersonalizadoIn) (relatorios.ResultadoPersonalizado, error) {
			return d.Relatorios.GerarDef(ctx, relatorios.PersonalizadoEntrada{Nome: in.Nome, Visibilidade: "eu", Definicao: in.Definicao}, in.Pagina, in.PorPag)
		})
	def(b, &mcp.Tool{Name: "salvar_relatorio_personalizado", Description: "Salva (ou altera, com id) um relatório personalizado sobre uma fonte do catálogo: colunas, filtros, agrupamento, meses como colunas (pivot), fórmulas simples e visibilidade (eu, todos com acesso à fonte ou grupos). Requer escopo mcp:write; apenas o dono altera. Não concede acesso a dados: cada usuário vê apenas o que suas permissões liberam.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in SalvarPersonalizadoIn) (relatorios.RelatorioPersonalizado, error) {
			e := relatorios.PersonalizadoEntrada{Nome: in.Nome, Visibilidade: in.Visibilidade, Grupos: in.Grupos, Definicao: in.Definicao}
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return relatorios.RelatorioPersonalizado{}, err
			}
			if id == uuid.Nil {
				return d.Relatorios.CriarPersonalizado(ctx, e)
			}
			return d.Relatorios.AtualizarPersonalizado(ctx, id, e)
		})
	def(b, &mcp.Tool{Name: "excluir_relatorio_personalizado", Description: "Exclui um relatório personalizado seu. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in struct {
			ID string `json:"id" jsonschema:"id (uuid) do relatório personalizado"`
		}) (struct {
			Excluido bool `json:"excluido"`
		}, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return struct {
					Excluido bool `json:"excluido"`
				}{}, err
			}
			err = d.Relatorios.ExcluirPersonalizado(ctx, id)
			return struct {
				Excluido bool `json:"excluido"`
			}{err == nil}, err
		})
}
