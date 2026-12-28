package acesso

import "slices"

// Catálogo das chaves de limite (PERM-08, docs/modulos/permissoes-v2.md §10.1). A tabela `limites` só guarda valores: o que cada chave
// significa, em que unidade, para que lado o limite é mais permissivo e se já vale no sistema mora aqui.

// DirecaoLimite diz qual lado do número é o mais permissivo.
type DirecaoLimite string

const (
	// DirecaoMax: maior é mais permissivo (desconto, valor máximo, prazo, parcelas, janelas). O padrão da maioria das chaves.
	DirecaoMax DirecaoLimite = "max"
	// DirecaoMin: menor é mais permissivo (preço mínimo, pedido mínimo, entrada mínima): o motor inverte max e min.
	DirecaoMin DirecaoLimite = "min"
)

// TipoLimite é o formato do valor de uma chave.
type TipoLimite string

const (
	TipoLimiteNumero   TipoLimite = "numero"   // livre_ate e teto
	TipoLimiteBooleano TipoLimite = "booleano" // pode ou não pode (faixa de aprovação à parte)
	TipoLimiteConjunto TipoLimite = "conjunto" // listas livres e com aprovação (tabelas, formas)
)

// Acúmulo de uma chave (§11): o limite vale sobre o que a pessoa já consumiu no período.
const (
	AcumulaDia = "dia"
	AcumulaMes = "mes"
)

// UnidadeMicroUSD é a unidade dos gastos de IA: milionésimos de dólar, como o razão `ia_gastos`. A tela mostra e recebe em US$.
const UnidadeMicroUSD = "micro-US$"

// ChaveLimite é uma entrada do catálogo.
type ChaveLimite struct {
	Chave   string        `json:"chave"`
	Nome    string        `json:"nome"`
	Unidade string        `json:"unidade" doc:"%, R$, nº, dias, horas ou micro-US$; vazio nas chaves que não são numéricas"`
	Direcao DirecaoLimite `json:"direcao" enum:"max,min" doc:"max: maior é mais permissivo; min: menor é mais permissivo"`
	Tipo    TipoLimite    `json:"tipo" enum:"numero,booleano,conjunto"`
	// Exclusivo: a aprovação começa NO limite (alçada: «a partir de R$ 5.000»). Nas demais, o limite ainda é livre (desconto «até 10%»).
	Exclusivo bool   `json:"exclusivo" doc:"A aprovação começa no próprio valor do limite (alçada); nas demais o valor do limite ainda é livre"`
	Acumula   string `json:"acumula,omitempty" doc:"dia ou mes quando o limite vale sobre o consumo acumulado (PERM-12)"`
	Conferida string `json:"conferida_em" doc:"Onde o sistema confere a chave"`
	// Aplicada diz se o sistema já confere a chave (só então o editor a deixa gravar): as outras estão no catálogo e chegam com as tarefas
	// PERM-09 a PERM-12, sem mudar a chave nem a tabela.
	Aplicada bool `json:"aplicada" doc:"O sistema já verifica esta chave; as demais serão incluídas posteriormente"`
	// Editavel: o editor grava a chave (numérica e já conferida).
	Editavel bool `json:"editavel" doc:"O editor de limites grava esta chave"`
	// Legado: de onde vem o valor enquanto a coluna antiga existir (escrita dupla por uma versão). Vazio = só a tabela `limites`.
	Legado string `json:"legado,omitempty" doc:"Cadastro de onde o valor ainda é mantido (espelho de uma versão)"`
}

// Modulo é o módulo do motor (acesso_config.modo) da chave: o primeiro trecho, como nas ações.
func (c ChaveLimite) Modulo() string { return ModuloDe(Acao(c.Chave)) }

// Chaves de limite de venda (PERM-09).
const (
	LimiteDescontoItem      = "vendas.desconto_item_pct"
	LimitePrecoMinCusto     = "vendas.preco_minimo_custo_pct"
	LimitePrecoMinTabelaPct = "vendas.preco_minimo_tabela_pct"
	LimitePrecoMinTabela    = "vendas.preco_minimo_tabela"
	LimiteEditarPreco       = "vendas.editar_preco"
	LimiteTabelas           = "vendas.tabelas_preco"
	LimitePedidoMinimo      = "vendas.pedido_minimo"
	LimiteValorMaxPedido    = "vendas.valor_max_pedido"
	LimiteFormas            = "vendas.formas_pagamento"
	LimiteParcelasMax       = "vendas.parcelas_max"
	LimitePrazoMax          = "vendas.prazo_max_dias"
	LimitePrazoMedio        = "vendas.prazo_medio_max_dias"
	LimiteEntradaMin        = "vendas.entrada_min_pct"
)

// Chaves de limite que o sistema confere hoje.
const (
	LimiteDescontoPedido  = "vendas.desconto_pedido_pct"
	LimiteAlcadaVenda     = "vendas.alcada_valor"
	LimiteAlcadaDesconto  = "vendas.alcada_desconto_pct"
	LimiteAlcadaCompra    = "compras.valor"
	LimiteAlcadaPagamento = "financeiro.pagamento_valor"
	// LimiteAprovacaoValor (PERM-13b): até quanto quem aprova decide uma compra, um pagamento ou uma venda. Vale em qualquer modo.
	LimiteAprovacaoValor = "alcada.aprovacao_valor_max"
)

const (
	legadoFuncionario = "Cadastro do funcionário (desconto máximo)"
	legadoAlcada      = "Alçada (Configurações)"
)

func chaveNum(chave, nome, un string, dir DirecaoLimite, conferida string) ChaveLimite {
	return ChaveLimite{Chave: chave, Nome: nome, Unidade: un, Direcao: dir, Tipo: TipoLimiteNumero, Conferida: conferida}
}

var catalogoLimites = func() []ChaveLimite {
	acum := func(c ChaveLimite, a string) ChaveLimite { c.Acumula = a; return c }
	aplicada := func(c ChaveLimite, legado string, exclusivo bool) ChaveLimite {
		c.Aplicada, c.Legado, c.Exclusivo = true, legado, exclusivo
		return c
	}
	outro := func(chave, nome string, t TipoLimite, conferida string) ChaveLimite {
		return ChaveLimite{Chave: chave, Nome: nome, Direcao: DirecaoMax, Tipo: t, Conferida: conferida}
	}
	// regra marca a chave nova já conferida (sem cadastro antigo por trás, sem começar no próprio valor)
	regra := func(c ChaveLimite) ChaveLimite { c.Aplicada = true; return c }
	lista := []ChaveLimite{
		// Vendas — preço e desconto
		regra(chaveNum(LimiteDescontoItem, "Desconto por item", "%", DirecaoMax, "Linhas do pedido")),
		aplicada(chaveNum(LimiteDescontoPedido, "Desconto no pedido", "%", DirecaoMax, "Salvar o pedido"), legadoFuncionario, false),
		regra(acum(chaveNum("vendas.desconto_mensal_valor", "Teto mensal de desconto", "R$", DirecaoMax, "Gerar a venda"), AcumulaMes)),
		// preço mínimo (três modos, um por chave; os que estiverem configurados valem juntos, o mais restritivo vence)
		regra(chaveNum(LimitePrecoMinCusto, "Preço mínimo: custo mais", "%", DirecaoMin, "Linhas do pedido")),
		regra(chaveNum(LimitePrecoMinTabelaPct, "Preço mínimo: tabela menos", "%", DirecaoMax, "Linhas do pedido")),
		regra(outro(LimitePrecoMinTabela, "Preço mínimo: não abaixo da tabela", TipoLimiteConjunto, "Linhas do pedido")),
		regra(outro(LimiteEditarPreco, "Editar o preço da linha", TipoLimiteBooleano, "Linhas do pedido")),
		regra(outro(LimiteTabelas, "Tabelas de preço permitidas", TipoLimiteConjunto, "Escolha da tabela")),
		regra(chaveNum(LimitePedidoMinimo, "Pedido mínimo", "R$", DirecaoMin, "Gerar a venda")),
		regra(chaveNum(LimiteValorMaxPedido, "Valor máximo por pedido", "R$", DirecaoMax, "Gerar a venda")),
		regra(acum(chaveNum("vendas.valor_max_dia", "Valor máximo vendido no dia", "R$", DirecaoMax, "Gerar a venda"), AcumulaDia)),
		aplicada(chaveNum(LimiteAlcadaVenda, "Alçada de venda: valor", "R$", DirecaoMax, "Gerar a venda"), legadoAlcada, true),
		aplicada(chaveNum(LimiteAlcadaDesconto, "Alçada de venda: desconto médio", "%", DirecaoMax, "Gerar a venda"), legadoAlcada, true),
		regra(chaveNum(LimiteAprovacaoValor, "Aprovar até (compra, pagamento ou venda)", "R$", DirecaoMax, "Decidir uma aprovação, em qualquer modo")),
		// Vendas — pagamento e crédito
		regra(outro(LimiteFormas, "Formas de pagamento permitidas", TipoLimiteConjunto, "Parcelas do pedido")),
		regra(chaveNum(LimiteParcelasMax, "Parcelas", "nº", DirecaoMax, "Parcelas do pedido")),
		regra(chaveNum(LimitePrazoMax, "Prazo da última parcela", "dias", DirecaoMax, "Parcelas do pedido")),
		regra(chaveNum(LimitePrazoMedio, "Prazo médio", "dias", DirecaoMax, "Parcelas do pedido")),
		regra(chaveNum(LimiteEntradaMin, "Entrada mínima", "%", DirecaoMin, "Parcelas do pedido")),
		regra(outro("credito.vender_cliente_bloqueado", "Vender a cliente bloqueado", TipoLimiteBooleano, "Gerar a venda")),
		regra(chaveNum("credito.dias_atraso_max", "Atraso tolerado do cliente", "dias", DirecaoMax, "Gerar a venda a prazo")),
		regra(chaveNum("credito.exceder_limite_valor", "Exceder o limite de crédito", "R$", DirecaoMax, "Gerar a venda a prazo")),
		regra(outro("credito.venda_prazo_sem_limite", "Vender a prazo a cliente sem limite", TipoLimiteBooleano, "Gerar a venda a prazo")),
		// Vendas — janelas e reversões
		regra(chaveNum("vendas.cancelar_janela_h", "Cancelar ou estornar venda", "horas", DirecaoMax, "Cancelar a venda")),
		regra(chaveNum("vendas.editar_apos_venda_h", "Editar venda gerada", "horas", DirecaoMax, "Editar a venda")),
		regra(chaveNum("vendas.devolucao_janela_dias", "Prazo da devolução", "dias", DirecaoMax, "Registrar devolução")),
		regra(chaveNum("vendas.devolucao_valor_max", "Valor por devolução", "R$", DirecaoMax, "Registrar devolução")),
		regra(chaveNum("vendas.vale_valor_max", "Valor por vale-compra", "R$", DirecaoMax, "Emitir vale")),
		// Financeiro
		aplicada(chaveNum(LimiteAlcadaPagamento, "Valor por baixa de pagamento", "R$", DirecaoMax, "Baixar conta a pagar"), legadoAlcada, true),
		regra(chaveNum("financeiro.baixa_receber_valor", "Valor por baixa de recebimento", "R$", DirecaoMax, "Baixar conta a receber")),
		regra(chaveNum("financeiro.desconto_baixa_pct", "Desconto na baixa", "%", DirecaoMax, "Baixar conta")),
		regra(chaveNum("financeiro.dispensa_juros_pct", "Juros e multa dispensados", "%", DirecaoMax, "Baixar conta")),
		regra(chaveNum("financeiro.estorno_janela_h", "Estornar baixa", "horas", DirecaoMax, "Estornar baixa")),
		regra(chaveNum("financeiro.lancamento_valor", "Valor de lançamento manual", "R$", DirecaoMax, "Criar conta")),
		regra(acum(chaveNum("financeiro.pagamentos_dia_valor", "Pagamentos no dia", "R$", DirecaoMax, "Baixar conta a pagar"), AcumulaDia)),
		// Compras e estoque
		aplicada(chaveNum(LimiteAlcadaCompra, "Valor da compra", "R$", DirecaoMax, "Lançar a compra"), legadoAlcada, true),
		regra(acum(chaveNum("compras.mensal_valor", "Teto mensal de compras", "R$", DirecaoMax, "Lançar a compra"), AcumulaMes)),
		regra(chaveNum("estoque.ajuste_valor", "Valor do ajuste de estoque", "R$", DirecaoMax, "Ajustar estoque")),
		regra(chaveNum("estoque.ajuste_qtd_pct", "Variação do ajuste sobre o saldo", "%", DirecaoMax, "Ajustar estoque")),
		regra(chaveNum("estoque.contagem_diferenca_valor", "Diferença de contagem", "R$", DirecaoMax, "Fechar contagem")),
		// Fiscal
		regra(chaveNum("fiscal.cancelar_janela_h", "Cancelar nota (janela interna)", "horas", DirecaoMax, "Cancelar nota")),
		regra(chaveNum("fiscal.nota_valor", "Valor da nota avulsa", "R$", DirecaoMax, "Emitir nota avulsa")),
		// IA (acumulados pelo razão ia_gastos)
		regra(chaveNum("ia.proposta_valor_max", "Valor máximo de cada proposta da IA", "R$", DirecaoMax, "Propostas da IA")),
		regra(acum(chaveNum("ia.gasto_dia", "Gasto de IA no dia", UnidadeMicroUSD, DirecaoMax, "Reserva de gasto da IA"), AcumulaDia)),
		regra(acum(chaveNum("ia.gasto_mes", "Gasto de IA no mês", UnidadeMicroUSD, DirecaoMax, "Reserva de gasto da IA"), AcumulaMes)),
	}
	for i := range lista {
		lista[i].Editavel = lista[i].Aplicada
	}
	return lista
}()

// CatalogoLimites devolve as chaves de limite na ordem do §10.1 (cópia: o chamador pode alterar).
func CatalogoLimites() []ChaveLimite { return slices.Clone(catalogoLimites) }

// InfoLimite devolve a entrada do catálogo de uma chave.
func InfoLimite(chave string) (ChaveLimite, bool) {
	for _, c := range catalogoLimites {
		if c.Chave == chave {
			return c, true
		}
	}
	return ChaveLimite{}, false
}
