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
	TipoLimiteRegra    TipoLimite = "regra"    // modo + valor (preço mínimo)
)

// Acúmulo de uma chave (§11): o limite vale sobre o que a pessoa já consumiu no período.
const (
	AcumulaDia = "dia"
	AcumulaMes = "mes"
)

// ChaveLimite é uma entrada do catálogo.
type ChaveLimite struct {
	Chave   string        `json:"chave"`
	Nome    string        `json:"nome"`
	Unidade string        `json:"unidade" doc:"%, R$, nº, dias, horas ou micro-US$; vazio nas chaves que não são numéricas"`
	Direcao DirecaoLimite `json:"direcao" enum:"max,min" doc:"max: maior é mais permissivo; min: menor é mais permissivo"`
	Tipo    TipoLimite    `json:"tipo" enum:"numero,booleano,conjunto,regra"`
	// Exclusivo: a aprovação começa NO limite (alçada: «a partir de R$ 5.000»). Nas demais, o limite ainda é livre (desconto «até 10%»).
	Exclusivo bool   `json:"exclusivo" doc:"A aprovação começa no próprio valor do limite (alçada); nas demais o valor do limite ainda é livre"`
	Acumula   string `json:"acumula,omitempty" doc:"dia ou mes quando o limite vale sobre o consumo acumulado (PERM-12)"`
	Conferida string `json:"conferida_em" doc:"Onde o sistema confere a chave"`
	// Aplicada diz se o sistema já confere a chave (só então o editor a deixa gravar): as outras estão no catálogo e chegam com as tarefas
	// PERM-09 a PERM-12, sem mudar a chave nem a tabela.
	Aplicada bool `json:"aplicada" doc:"O sistema já confere esta chave; as demais chegam com as próximas tarefas"`
	// Editavel: o editor grava a chave (numérica e já conferida).
	Editavel bool `json:"editavel" doc:"O editor de limites grava esta chave"`
	// Legado: de onde vem o valor enquanto a coluna antiga existir (escrita dupla por uma versão). Vazio = só a tabela `limites`.
	Legado string `json:"legado,omitempty" doc:"Cadastro de onde o valor ainda é mantido (espelho de uma versão)"`
}

// Modulo é o módulo do motor (acesso_config.modo) da chave: o primeiro trecho, como nas ações.
func (c ChaveLimite) Modulo() string { return ModuloDe(Acao(c.Chave)) }

// Chaves de limite que o sistema confere hoje.
const (
	LimiteDescontoPedido  = "vendas.desconto_pedido_pct"
	LimiteAlcadaVenda     = "vendas.alcada_valor"
	LimiteAlcadaDesconto  = "vendas.alcada_desconto_pct"
	LimiteAlcadaCompra    = "compras.valor"
	LimiteAlcadaPagamento = "financeiro.pagamento_valor"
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
	lista := []ChaveLimite{
		// Vendas — preço e desconto
		chaveNum("vendas.desconto_item_pct", "Desconto por item", "%", DirecaoMax, "Linhas do pedido"),
		aplicada(chaveNum(LimiteDescontoPedido, "Desconto no pedido", "%", DirecaoMax, "Salvar o pedido"), legadoFuncionario, false),
		acum(chaveNum("vendas.desconto_mensal_valor", "Teto mensal de desconto", "R$", DirecaoMax, "Gerar a venda"), AcumulaMes),
		{Chave: "vendas.preco_minimo", Nome: "Preço mínimo", Direcao: DirecaoMin, Tipo: TipoLimiteRegra, Conferida: "Linhas do pedido"},
		outro("vendas.editar_preco", "Editar o preço da linha", TipoLimiteBooleano, "Linhas do pedido"),
		outro("vendas.tabelas_preco", "Tabelas de preço permitidas", TipoLimiteConjunto, "Escolha da tabela"),
		chaveNum("vendas.pedido_minimo", "Pedido mínimo", "R$", DirecaoMin, "Gerar a venda"),
		chaveNum("vendas.valor_max_pedido", "Valor máximo por pedido", "R$", DirecaoMax, "Gerar a venda"),
		acum(chaveNum("vendas.valor_max_dia", "Valor máximo vendido no dia", "R$", DirecaoMax, "Gerar a venda"), AcumulaDia),
		aplicada(chaveNum(LimiteAlcadaVenda, "Alçada de venda: valor", "R$", DirecaoMax, "Gerar a venda"), legadoAlcada, true),
		aplicada(chaveNum(LimiteAlcadaDesconto, "Alçada de venda: desconto médio", "%", DirecaoMax, "Gerar a venda"), legadoAlcada, true),
		// Vendas — pagamento e crédito
		outro("vendas.formas_pagamento", "Formas de pagamento permitidas", TipoLimiteConjunto, "Parcelas do pedido"),
		chaveNum("vendas.parcelas_max", "Parcelas", "nº", DirecaoMax, "Parcelas do pedido"),
		chaveNum("vendas.prazo_max_dias", "Prazo da última parcela", "dias", DirecaoMax, "Parcelas do pedido"),
		chaveNum("vendas.prazo_medio_max_dias", "Prazo médio", "dias", DirecaoMax, "Parcelas do pedido"),
		chaveNum("vendas.entrada_min_pct", "Entrada mínima", "%", DirecaoMin, "Parcelas do pedido"),
		outro("credito.vender_cliente_bloqueado", "Vender a cliente bloqueado", TipoLimiteBooleano, "Gerar a venda"),
		chaveNum("credito.dias_atraso_max", "Atraso tolerado do cliente", "dias", DirecaoMax, "Gerar a venda a prazo"),
		chaveNum("credito.exceder_limite_valor", "Passar do limite de crédito", "R$", DirecaoMax, "Gerar a venda a prazo"),
		outro("credito.venda_prazo_sem_limite", "Vender a prazo a cliente sem limite", TipoLimiteBooleano, "Gerar a venda a prazo"),
		// Vendas — janelas e reversões
		chaveNum("vendas.cancelar_janela_h", "Cancelar ou estornar venda", "horas", DirecaoMax, "Cancelar a venda"),
		chaveNum("vendas.editar_apos_venda_h", "Editar venda gerada", "horas", DirecaoMax, "Editar a venda"),
		chaveNum("vendas.devolucao_janela_dias", "Prazo da devolução", "dias", DirecaoMax, "Registrar devolução"),
		chaveNum("vendas.devolucao_valor_max", "Valor por devolução", "R$", DirecaoMax, "Registrar devolução"),
		chaveNum("vendas.vale_valor_max", "Valor por vale-compra", "R$", DirecaoMax, "Emitir vale"),
		// Financeiro
		aplicada(chaveNum(LimiteAlcadaPagamento, "Valor por baixa de pagamento", "R$", DirecaoMax, "Baixar conta a pagar"), legadoAlcada, true),
		chaveNum("financeiro.baixa_receber_valor", "Valor por baixa de recebimento", "R$", DirecaoMax, "Baixar conta a receber"),
		chaveNum("financeiro.desconto_baixa_pct", "Desconto na baixa", "%", DirecaoMax, "Baixar conta"),
		chaveNum("financeiro.dispensa_juros_pct", "Juros e multa dispensados", "%", DirecaoMax, "Baixar conta"),
		chaveNum("financeiro.estorno_janela_h", "Estornar baixa", "horas", DirecaoMax, "Estornar baixa"),
		chaveNum("financeiro.lancamento_valor", "Valor de lançamento manual", "R$", DirecaoMax, "Criar conta"),
		acum(chaveNum("financeiro.pagamentos_dia_valor", "Pagamentos no dia", "R$", DirecaoMax, "Baixar conta a pagar"), AcumulaDia),
		// Compras e estoque
		aplicada(chaveNum(LimiteAlcadaCompra, "Valor da compra", "R$", DirecaoMax, "Lançar a compra"), legadoAlcada, true),
		acum(chaveNum("compras.mensal_valor", "Teto mensal de compras", "R$", DirecaoMax, "Lançar a compra"), AcumulaMes),
		chaveNum("estoque.ajuste_valor", "Valor do ajuste de estoque", "R$", DirecaoMax, "Ajustar estoque"),
		chaveNum("estoque.ajuste_qtd_pct", "Variação do ajuste sobre o saldo", "%", DirecaoMax, "Ajustar estoque"),
		chaveNum("estoque.contagem_diferenca_valor", "Diferença de contagem", "R$", DirecaoMax, "Fechar contagem"),
		// Fiscal
		chaveNum("fiscal.cancelar_janela_h", "Cancelar nota (janela interna)", "horas", DirecaoMax, "Cancelar nota"),
		chaveNum("fiscal.nota_valor", "Valor da nota avulsa", "R$", DirecaoMax, "Emitir nota avulsa"),
		// IA (acumulados pelo razão ia_gastos)
		chaveNum("ia.proposta_valor_max", "Valor máximo de cada proposta da IA", "R$", DirecaoMax, "Propostas da IA"),
		acum(chaveNum("ia.gasto_dia", "Gasto de IA no dia", "micro-US$", DirecaoMax, "Reserva de gasto da IA"), AcumulaDia),
		acum(chaveNum("ia.gasto_mes", "Gasto de IA no mês", "micro-US$", DirecaoMax, "Reserva de gasto da IA"), AcumulaMes),
	}
	for i := range lista {
		lista[i].Editavel = lista[i].Tipo == TipoLimiteNumero && lista[i].Aplicada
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
