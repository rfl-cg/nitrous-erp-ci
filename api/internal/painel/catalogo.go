package painel

import (
	"context"
	"strconv"

	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/relatorios"
)

// Formatos de dados que a web sabe desenhar.
const (
	FormatoKPI       = "kpi"
	FormatoSerie     = "serie"
	FormatoRanking   = "ranking"
	FormatoFunil     = "funil"
	FormatoFluxo     = "fluxo"
	FormatoLista     = "lista"
	FormatoCadastros = "cadastros"
	FormatoAtalhos   = "atalhos"
	FormatoMetas     = "metas"
)

const (
	permVendas = "relatorios.vendas.ver"
	permCustos = "relatorios.custos.ver"
)

type PainelOpcaoValor struct {
	Valor  string `json:"valor"`
	Rotulo string `json:"rotulo"`
}

type PainelOpcaoDef struct {
	ID      string             `json:"id"`
	Rotulo  string             `json:"rotulo"`
	Tipo    string             `json:"tipo" enum:"escolha,inteiro,data"`
	Valores []PainelOpcaoValor `json:"valores" doc:"Apenas nas opções do tipo escolha"`
	Padrao  string             `json:"padrao"`
	Minimo  int                `json:"minimo"`
	Maximo  int                `json:"maximo"`
}

type PainelWidgetInfo struct {
	Tipo              string           `json:"tipo"`
	Nome              string           `json:"nome"`
	Descricao         string           `json:"descricao"`
	Grupo             string           `json:"grupo"`
	Origem            string           `json:"origem" doc:"Origem do dado"`
	Rota              string           `json:"rota" doc:"Relatório ou lista de origem, para o drill-down"`
	Formato           string           `json:"formato" enum:"kpi,serie,ranking,funil,fluxo,lista,cadastros,atalhos,metas,implantacao"`
	Tamanhos          []string         `json:"tamanhos"`
	TamanhoPadrao     string           `json:"tamanho_padrao"`
	Opcoes            []PainelOpcaoDef `json:"opcoes"`
	Permissoes        []string         `json:"permissoes" doc:"Todas são exigidas; «a|b» = qualquer uma"`
	Liberado          bool             `json:"liberado"`
	PermissaoFaltante string           `json:"permissao_faltante"`
}

type widgetDef struct {
	Tipo, Nome, Descricao, Grupo, Origem, Rota, Formato string
	Tamanhos                                            []string
	Opcoes                                              []PainelOpcaoDef
	Perms                                               []string
	Periodo                                             bool // aceita de, ate e comparar
	Vendas                                              bool // dado de venda: vale o escopo do vendedor
	Usuario                                             bool // o dado depende do usuário (cache por usuário)
	Run                                                 func(s *Service, c *contexto) (any, error)
}

func escolha(id, rotulo, padrao string, pares ...string) PainelOpcaoDef {
	o := PainelOpcaoDef{ID: id, Rotulo: rotulo, Tipo: "escolha", Padrao: padrao, Valores: []PainelOpcaoValor{}}
	for i := 0; i+1 < len(pares); i += 2 {
		o.Valores = append(o.Valores, PainelOpcaoValor{pares[i], pares[i+1]})
	}
	return o
}

func periodoOpcoes() []PainelOpcaoDef {
	return []PainelOpcaoDef{
		{ID: "de", Rotulo: "Período próprio: de", Tipo: "data", Valores: []PainelOpcaoValor{}},
		{ID: "ate", Rotulo: "Período próprio: até", Tipo: "data", Valores: []PainelOpcaoValor{}},
		escolha("comparar", "Comparação", "herdar", "herdar", "Igual ao painel", "nenhum", "Não comparar", "anterior", "Período anterior", "ano_passado", "Mesmo período do ano passado"),
	}
}

var (
	opSerie  = escolha("minigrafico", "Gráfico pequeno", "area", "area", "Barras", "linha", "Linha", "nenhum", "Sem gráfico")
	opTopo   = escolha("topo", "Quantos mostrar", "5", "5", "Top 5", "10", "Top 10")
	permVend = []string{permVendas, "vendas.vendas.ver"}
	// o resumo financeiro só calcula o saldo das contas com financeiro.auxiliares.ver ou com receber e pagar juntos:
	// (A ou R) e (A ou P)
	permSaldo = []string{"financeiro.auxiliares.ver|financeiro.receber.ver", "financeiro.auxiliares.ver|financeiro.pagar.ver"}
)

func com(ops ...PainelOpcaoDef) []PainelOpcaoDef {
	return append(periodoOpcoes(), ops...)
}

func semOpcoes() []PainelOpcaoDef { return []PainelOpcaoDef{} }

// catalogo é a lista de widgets, na ordem em que a web os mostra.
func catalogo() []*widgetDef {
	kpiVendas := func(tipo, nome, desc string, extra ...string) *widgetDef {
		return &widgetDef{Tipo: tipo, Nome: nome, Descricao: desc, Grupo: "Vendas", Origem: "Relatório de vendas", Rota: "/relatorios/vendas/vendas", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: com(opSerie), Perms: append(append([]string{}, permVend...), extra...), Periodo: true, Vendas: true, Run: runKPIVendas}
	}
	return []*widgetDef{
		kpiVendas("kpi_faturamento", "Faturamento", "Valor total das vendas do período."),
		kpiVendas("kpi_vendas", "Vendas realizadas", "Quantidade de vendas do período."),
		kpiVendas("kpi_ticket", "Ticket médio", "Valor médio por venda."),
		kpiVendas("kpi_lucro", "Lucro bruto, markup e margem", "Lucro bruto, markup sobre o custo e margem sobre a venda.", permCustos),
		{Tipo: "kpi_roi_campanhas", Nome: "ROI das campanhas", Descricao: "Retorno do lucro bruto sobre o investimento em campanhas. O investimento é da empresa toda, então só quem vê as vendas de todos.", Grupo: "Vendas", Origem: "Relatório de ROI", Rota: "/relatorios/roi", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: com(), Perms: []string{permVendas, "vendas.vendas.ver", permCustos, marketing.VerCampanhasROI, permTodasVendas}, Periodo: true, Run: runROICampanhas},
		{Tipo: "kpi_nps", Nome: "Satisfação (NPS)", Descricao: "NPS (promotores menos detratores, de -100 a 100) e nota média da pesquisa pós-venda no período.", Grupo: "Vendas", Origem: "Relatório de satisfação", Rota: "/relatorios/vendas/satisfacao", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: com(), Perms: permVend, Periodo: true, Vendas: true, Run: runKPINPS},
		{Tipo: "kpi_comissao", Nome: "Minha comissão", Descricao: "Comissão do período do vendedor vinculado ao seu usuário.", Grupo: "Vendas", Origem: "Comissões", Rota: "/vendas/comissoes", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: com(), Perms: []string{"vendas.comissoes.ver|vendas.comissoes.todos"}, Periodo: true, Usuario: true, Run: runKPIComissao},
		{Tipo: "kpi_receber", Nome: "A receber", Descricao: "Saldo a receber com vencimento no período.", Grupo: "Financeiro", Origem: "Resumo financeiro", Rota: "/financeiro/contas-a-receber", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: com(), Perms: []string{"financeiro.receber.ver"}, Periodo: true, Run: runKPIFinanceiro},
		{Tipo: "kpi_pagar", Nome: "A pagar", Descricao: "Saldo a pagar com vencimento no período.", Grupo: "Financeiro", Origem: "Resumo financeiro", Rota: "/financeiro/contas-a-pagar", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: com(), Perms: []string{"financeiro.pagar.ver"}, Periodo: true, Run: runKPIFinanceiro},
		{Tipo: "kpi_saldo_contas", Nome: "Saldo das contas", Descricao: "Soma dos saldos das contas bancárias ativas.", Grupo: "Financeiro", Origem: "Resumo financeiro", Rota: "/financeiro/contas-bancarias", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: semOpcoes(), Perms: permSaldo, Run: runKPIFinanceiro},
		{Tipo: "kpi_inativos", Nome: "Clientes inativos", Descricao: "Clientes sem comprar, taxa de churn e receita estimada.", Grupo: "Cadastros", Origem: "Clientes inativos", Rota: "/relatorios/cadastros/clientes-inativos", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: semOpcoes(), Perms: relatorios.PermsInativos, Vendas: true, Run: runInativos},
		{Tipo: "kpi_carteira_risco", Nome: "Carteira em risco", Descricao: "Clientes que pararam de comprar no ritmo deles e o valor que deixou de entrar.", Grupo: "Cadastros", Origem: "Carteira em risco", Rota: "/relatorios/vendas/carteira-em-risco", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: semOpcoes(), Perms: relatorios.PermsCarteira, Vendas: true, Run: runCarteiraRisco},
		{Tipo: "kpi_capital_giro", Nome: "Capital de giro", Descricao: "Caixa mais contas a receber e estoque a custo, menos contas a pagar. Considera os saldos atuais das lojas selecionadas.", Grupo: "Financeiro", Origem: "Financeiro e estoque", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: semOpcoes(), Perms: []string{permCustos, "financeiro.receber.ver", "financeiro.pagar.ver"}, Run: runCapitalGiro},
		{Tipo: "kpi_capital_parado", Nome: "Capital parado", Descricao: "Estoque a custo sem venda há 90 dias ou mais, nas lojas selecionadas (ignora o período).", Grupo: "Estoque", Origem: "Giro do estoque", Rota: "/relatorios/estoque/giro-estoque", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: semOpcoes(), Perms: append(append([]string{}, relatorios.PermsSaldoVenda...), permCustos), Run: runCapitalParado},
		{Tipo: "kpi_atraso", Nome: "Em atraso", Descricao: "Contas a receber vencidas e ainda em aberto (ignora o período).", Grupo: "Financeiro", Origem: "Resumo financeiro", Rota: "/financeiro/contas-a-receber", Formato: FormatoKPI,
			Tamanhos: []string{"S", "M"}, Opcoes: semOpcoes(), Perms: []string{"financeiro.receber.ver"}, Run: runKPIFinanceiro},
		{Tipo: "vendas_tempo", Nome: "Vendas ao longo do tempo", Descricao: "Faturamento ou número de vendas por dia ou por mês.", Grupo: "Vendas", Origem: "Relatório de vendas", Rota: "/relatorios/vendas/vendas", Formato: FormatoSerie,
			Tamanhos: []string{"M", "L"}, Perms: permVend, Periodo: true, Vendas: true, Run: runVendasTempo,
			Opcoes: com(escolha("metrica", "Métrica", "faturamento", "faturamento", "Faturamento", "vendas", "Número de vendas"),
				escolha("grafico", "Tipo de gráfico", "area", "area", "Área", "linha", "Linha", "barras", "Barras", "tabela", "Tabela"),
				escolha("agrupar", "Agrupar por", "auto", "auto", "Automático", "dia", "Dia", "mes", "Mês"))},
		{Tipo: "faturamento_loja", Nome: "Faturamento por loja", Descricao: "Valor vendido em cada loja.", Grupo: "Vendas", Origem: "Relatório de vendas", Rota: "/relatorios/vendas/vendas", Formato: FormatoSerie,
			Tamanhos: []string{"S", "M"}, Perms: permVend, Periodo: true, Vendas: true, Run: runFaturamentoLoja,
			Opcoes: com(escolha("grafico", "Tipo de gráfico", "barras", "barras", "Barras", "tabela", "Tabela"))},
		{Tipo: "produtos_top", Nome: "Produtos que mais vendem", Descricao: "Ranking de produtos por valor, quantidade ou lucro.", Grupo: "Vendas", Origem: "Relatório de produtos vendidos", Rota: "/relatorios/vendas/produtos-vendidos", Formato: FormatoRanking,
			Tamanhos: []string{"M", "L"}, Perms: permVend, Periodo: true, Vendas: true, Run: runProdutosTop,
			Opcoes: com(escolha("metrica", "Métrica", "valor", "valor", "Valor", "quantidade", "Quantidade", "lucro", "Lucro"), opTopo)},
		{Tipo: "clientes_top", Nome: "Clientes que mais compram", Descricao: "Ranking de clientes por valor ou quantidade.", Grupo: "Vendas", Origem: "Relatório de clientes que mais compram", Rota: "/relatorios/vendas/clientes-que-mais-compram", Formato: FormatoRanking,
			Tamanhos: []string{"M", "L"}, Perms: append(append([]string{}, permVend...), "cadastros.clientes.ver"), Periodo: true, Vendas: true, Run: runClientesTop,
			Opcoes: com(escolha("metrica", "Métrica", "valor", "valor", "Valor", "quantidade", "Quantidade"), opTopo)},
		{Tipo: "vendedores_comissao", Nome: "Vendedores e comissão", Descricao: "Comissão por vendedor (só a sua, sem a permissão de ver todos).", Grupo: "Vendas", Origem: "Comissões", Rota: "/vendas/comissoes", Formato: FormatoRanking,
			Tamanhos: []string{"M", "L"}, Perms: []string{"vendas.comissoes.ver|vendas.comissoes.todos"}, Periodo: true, Usuario: true, Run: runVendedores, Opcoes: com()},
		{Tipo: "vendas_dia_semana", Nome: "Vendas por dia da semana", Descricao: "Em que dias da semana a loja mais vende.", Grupo: "Vendas", Origem: "Relatório de vendas", Rota: "/relatorios/vendas/vendas", Formato: FormatoSerie,
			Tamanhos: []string{"M"}, Perms: permVend, Periodo: true, Vendas: true, Run: runDiaSemana,
			Opcoes: com(escolha("metrica", "Métrica", "faturamento", "faturamento", "Faturamento", "vendas", "Número de vendas"), escolha("grafico", "Tipo de gráfico", "barras", "barras", "Barras", "tabela", "Tabela"))},
		{Tipo: "formas_pagamento", Nome: "Formas de pagamento", Descricao: "Como os clientes pagaram as vendas do período.", Grupo: "Vendas", Origem: "Relatório de vendas (pagamentos)", Rota: "/relatorios/vendas/vendas", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: permVend, Periodo: true, Vendas: true, Run: runFormas,
			Opcoes: com(escolha("grafico", "Tipo de gráfico", "rosca", "rosca", "Rosca", "barras", "Barras", "tabela", "Tabela"))},
		{Tipo: "funil", Nome: "Orçamento para venda", Descricao: "Dos orçamentos do período, quantos foram convertidos em venda e quantos foram pagos.", Grupo: "Vendas", Origem: "Orçamentos e vendas", Rota: "/orcamentos", Formato: FormatoFunil,
			Tamanhos: []string{"M"}, Perms: []string{"vendas.orcamentos.ver"}, Periodo: true, Vendas: true, Run: runFunil, Opcoes: com()},
		{Tipo: "crm_pipeline", Nome: "Pipeline do CRM", Descricao: "Valor das oportunidades em aberto hoje, por etapa ou por vendedor. O vendedor vê só as suas.", Grupo: "Vendas", Origem: "Pipeline do CRM", Rota: "/relatorios/vendas/crm-pipeline", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: relatorios.PermsCRMFunil, Usuario: true, Run: runCRMPipeline,
			Opcoes: []PainelOpcaoDef{escolha("agrupar", "Agrupar por", "etapa", "etapa", "Etapa", "vendedor", "Vendedor")}},
		{Tipo: "crm_funil", Nome: "Funil de oportunidades", Descricao: "Das oportunidades criadas no período, quantas passaram por cada etapa do funil do CRM.", Grupo: "Vendas", Origem: "Funil do CRM", Rota: "/relatorios/vendas/crm-funil", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: relatorios.PermsCRMFunil, Periodo: true, Usuario: true, Run: runCRMFunil, Opcoes: com()},
		{Tipo: "crm_perdas", Nome: "Motivos de perda do CRM", Descricao: "Oportunidades perdidas no período, por motivo.", Grupo: "Vendas", Origem: "Ganhos e perdas do CRM", Rota: "/relatorios/vendas/crm-ganhos-perdas", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: relatorios.PermsCRMFunil, Periodo: true, Usuario: true, Run: runCRMPerdas, Opcoes: com()},
		{Tipo: "crm_previsao", Nome: "Previsão de vendas do CRM", Descricao: "Por mês (o atual e os 2 seguintes): vendido mais as oportunidades ponderadas pela probabilidade, contra a meta. O vendedor vê só a dele.", Grupo: "Vendas", Origem: "Previsão do CRM", Rota: "/relatorios/vendas/crm-previsao", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: relatorios.PermsCRMFunil, Usuario: true, Run: runCRMPrevisao, Opcoes: com()},
		{Tipo: "metas", Nome: "Metas de venda", Descricao: "Progresso do mês contra a meta da empresa, de cada loja e de cada vendedor, com o ritmo esperado.", Grupo: "Vendas", Origem: "Metas de venda", Rota: "/vendas/auxiliares?aba=metas", Formato: FormatoMetas,
			Tamanhos: []string{"M", "L"}, Perms: []string{"vendas.metas.ver"}, Vendas: true, Usuario: true, Run: runMetas, Opcoes: semOpcoes()},
		{Tipo: "contas_vencer", Nome: "Contas a vencer e vencidas", Descricao: "Lançamentos em aberto que vencem hoje, estão vencidos ou vencem em breve.", Grupo: "Financeiro", Origem: "Contas a receber e a pagar", Rota: "/financeiro/contas-a-receber", Formato: FormatoLista,
			Tamanhos: []string{"M", "L"}, Perms: []string{"financeiro.receber.ver|financeiro.pagar.ver"}, Run: runContasVencer,
			Opcoes: []PainelOpcaoDef{escolha("lado", "Lado", "receber", "receber", "A receber", "pagar", "A pagar"), escolha("aba", "Mostrar", "vencidas", "vencidas", "Vencidas", "hoje", "Vencem hoje", "proximos", "Próximos 7 dias"), opTopo}},
		{Tipo: "aging_financeiro", Nome: "Aging das contas", Descricao: "Quanto está em aberto a receber ou a pagar, por faixa de dias de atraso (ou de emissão), com o saldo de cada faixa e a porcentagem do total.", Grupo: "Financeiro", Origem: "Relatório de aging", Rota: "/relatorios/financeiro/aging-a-receber", Formato: FormatoRanking,
			Tamanhos: []string{"M", "L"}, Perms: []string{"relatorios.financeiro.ver", "financeiro.receber.ver|financeiro.pagar.ver"}, Run: runAging,
			Opcoes: []PainelOpcaoDef{escolha("lado", "Lado", "receber", "receber", "A receber", "pagar", "A pagar"), escolha("criterio", "Contar os dias por", "vencimento", "vencimento", "Vencimento", "emissao", "Emissão")}},
		{Tipo: "fluxo_projetado", Nome: "Fluxo de caixa projetado", Descricao: "Entradas, saídas e saldo projetado dos próximos dias, por vencimento.", Grupo: "Financeiro", Origem: "Fluxo de caixa", Rota: "/financeiro/fluxo-de-caixa", Formato: FormatoFluxo,
			Tamanhos: []string{"L"}, Perms: []string{"financeiro.relatorios.ver"}, Run: runFluxo,
			Opcoes: []PainelOpcaoDef{escolha("horizonte", "Horizonte", "30", "15", "15 dias", "30", "30 dias", "60", "60 dias", "90", "90 dias")}},
		{Tipo: "saldo_conta", Nome: "Saldo por conta", Descricao: "Saldo de cada conta bancária.", Grupo: "Financeiro", Origem: "Contas bancárias", Rota: "/financeiro/contas-bancarias", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: permSaldo, Run: runSaldoConta,
			Opcoes: []PainelOpcaoDef{escolha("grafico", "Tipo de gráfico", "barras", "barras", "Barras", "tabela", "Tabela")}},
		{Tipo: "boletos", Nome: "Boletos", Descricao: "Boletos por situação: a vencer, vencidos, pagos e em remessa.", Grupo: "Financeiro", Origem: "Boletos", Rota: "/financeiro/boletos", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: []string{"financeiro.boletos.ver"}, Periodo: true, Run: runBoletos, Opcoes: com()},
		{Tipo: "despesas_recorrentes", Nome: "Despesas recorrentes", Descricao: "Os gastos que se repetem todo mês (mesmo fornecedor, valor parecido em ao menos 3 dos últimos 6 meses), com a média mensal, e quantos lançamentos do período estão fora do padrão da conta.", Grupo: "Financeiro", Origem: "Relatório de despesas recorrentes", Rota: "/relatorios/financeiro/despesas-recorrentes", Formato: FormatoRanking,
			Tamanhos: []string{"M", "L"}, Perms: []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}, Periodo: true, Run: runDespesasRecorrentes, Opcoes: com(opTopo)},
		{Tipo: "estoque_alerta", Nome: "Estoque em alerta", Descricao: "Produtos abaixo do mínimo ou zerados.", Grupo: "Estoque", Origem: "Lista de produtos", Rota: "/itens", Formato: FormatoLista,
			Tamanhos: []string{"M", "L"}, Perms: []string{"relatorios.estoque.ver", "itens.produtos.ver"}, Run: runEstoque,
			Opcoes: []PainelOpcaoDef{escolha("lista", "Mostrar", "abaixo_minimo", "abaixo_minimo", "Abaixo do mínimo", "zerado", "Zerados"), opTopo}},
		{Tipo: "notas_situacao", Nome: "Notas fiscais por situação", Descricao: "Notas de produto e de serviço por situação.", Grupo: "Fiscal", Origem: "Notas fiscais e NFS-e", Rota: "/fiscal/nfe", Formato: FormatoRanking,
			Tamanhos: []string{"M"}, Perms: []string{"fiscal.notas.ver|fiscal.nfse.ver"}, Periodo: true, Run: runNotas,
			Opcoes: com(escolha("grafico", "Tipo de gráfico", "rosca", "rosca", "Rosca", "barras", "Barras", "tabela", "Tabela"))},
		{Tipo: "obrigacoes_proximas", Nome: "Próximas obrigações", Descricao: "Vencimentos fiscais dos próximos 30 dias (DAS, PIS e Cofins, IRPJ, CSLL) pelo regime de cada loja, só para consulta. Confira com a sua contabilidade.", Grupo: "Fiscal", Origem: "Dados fiscais das lojas", Rota: "/agenda", Formato: FormatoLista,
			Tamanhos: []string{"M"}, Perms: []string{calendario.Permissao}, Run: runObrigacoes, Opcoes: semOpcoes()},
		{Tipo: "agenda_hoje", Nome: "Agenda de hoje", Descricao: "Pendências de hoje na sua agenda (compromissos, tarefas, retornos e itens do sistema), com as tarefas e os retornos em aberto.", Grupo: "Agenda", Origem: "Agenda", Rota: "/agenda", Formato: FormatoLista,
			Tamanhos: []string{"M"}, Perms: []string{"agenda.ver"}, Usuario: true, Run: runAgendaHoje, Opcoes: semOpcoes()},
		{Tipo: "aniversariantes", Nome: "Aniversariantes da semana", Descricao: "Clientes que fazem aniversário nos próximos 7 dias.", Grupo: "Cadastros", Origem: "Cadastro de clientes", Rota: "/relatorios/cadastros/aniversariantes", Formato: FormatoLista,
			Tamanhos: []string{"M"}, Perms: []string{"cadastros.clientes.ver"}, Run: runAniversariantes, Opcoes: semOpcoes()},
		{Tipo: "cadastros", Nome: "Cadastros", Descricao: "Quantos clientes, fornecedores e funcionários existem.", Grupo: "Cadastros", Origem: "Cadastros", Rota: "/cadastros/clientes", Formato: FormatoCadastros,
			Tamanhos: []string{"M"}, Perms: []string{}, Run: runCadastros, Opcoes: semOpcoes()},
		{Tipo: "implantacao", Nome: "Implantação", Descricao: "Passos para começar a usar o sistema (empresa, lojas, certificado, financeiro, cadastros e primeira venda), marcados automaticamente pelos dados que já existem. Mostra só os passos que o seu grupo pode fazer.", Grupo: "Geral", Origem: "Dados da empresa, lojas, certificado, financeiro, itens, clientes e vendas", Rota: "", Formato: FormatoImplantacao,
			Tamanhos: []string{"L"}, Perms: []string{}, Run: runImplantacao, Opcoes: semOpcoes()},
		{Tipo: "versiculo", Nome: "Versículo do dia", Descricao: "Uma passagem bíblica em linguagem simples, renovada diariamente pelo horário de Brasília.", Grupo: "Geral", Origem: "Bíblia (paráfrases)", Formato: FormatoLista,
			Tamanhos: []string{"S"}, Perms: []string{}, Run: runVersiculo, Opcoes: semOpcoes()},
		{Tipo: "atalhos", Nome: "Atalhos", Descricao: "Ações rápidas disponíveis.", Grupo: "Geral", Origem: "Rotas do sistema", Rota: "", Formato: FormatoAtalhos,
			Tamanhos: []string{"S", "M"}, Perms: []string{}, Run: runAtalhos, Opcoes: semOpcoes()},
	}
}

var (
	listaCatalogo = catalogo()
	porTipo       = func() map[string]*widgetDef {
		m := map[string]*widgetDef{}
		for _, d := range listaCatalogo {
			m[d.Tipo] = d
		}
		return m
	}()
)

// faltante devolve a primeira permissão que o usuário não tem ("" = pode ver).
func (d *widgetDef) faltante(ctx context.Context) string {
	for _, p := range d.Perms {
		if err := perms.Require(ctx, p); err != nil {
			return p
		}
	}
	return ""
}

func (d *widgetDef) info(ctx context.Context) PainelWidgetInfo {
	f := d.faltante(ctx)
	tam := d.Tamanhos[0]
	return PainelWidgetInfo{Tipo: d.Tipo, Nome: d.Nome, Descricao: d.Descricao, Grupo: d.Grupo, Origem: d.Origem, Rota: d.Rota, Formato: d.Formato,
		Tamanhos: d.Tamanhos, TamanhoPadrao: tam, Opcoes: d.Opcoes, Permissoes: append([]string{}, d.Perms...), Liberado: f == "", PermissaoFaltante: f}
}

// validarOpcoes confere as opções de um widget contra o catálogo.
func (d *widgetDef) validarOpcoes(campo string, op map[string]string, f apperr.Fields) {
	defs := map[string]PainelOpcaoDef{}
	for _, o := range d.Opcoes {
		defs[o.ID] = o
	}
	for k, v := range op {
		o, ok := defs[k]
		if !ok {
			f.Add(campo+"."+k, "Opção desconhecida para este widget.")
			continue
		}
		switch o.Tipo {
		case "escolha":
			ok := false
			for _, x := range o.Valores {
				ok = ok || x.Valor == v
			}
			if !ok {
				f.Add(campo+"."+k, "Valor inválido.")
			}
		case "inteiro":
			if n, err := strconv.Atoi(v); err != nil || n < o.Minimo || n > o.Maximo {
				f.Add(campo+"."+k, "Número fora do limite.")
			}
		case "data":
			if v != "" && !dataValida(v) {
				f.Add(campo+"."+k, br.MsgDataFormato)
			}
		}
	}
	if op["de"] != "" && op["ate"] != "" && op["de"] > op["ate"] {
		f.Add(campo+".ate", "A data final não pode ser anterior à inicial.")
	} else if dataValida(op["de"]) && dataValida(op["ate"]) && periodoLongo(op["de"], op["ate"]) {
		f.Add(campo+".ate", "O período máximo do widget é de 5 anos.")
	}
}
