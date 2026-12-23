package acesso

import "fmt"

// Dono diz, por domínio de registro, a tabela e quem é o dono de uma linha (permissoes-v2.md §9.1, o vínculo «Zanzibar» simplificado). O
// predicado SQL do escopo sai daqui: um único lugar escreve «o que é meu» de cada domínio, e as listas, o registro único, os relatórios e o
// painel só o aplicam.
type Dono struct {
	Tabela string // tabela do registro (a consulta de registro único confere o id nela)
	Rotulo string // «Cliente» → o 404 «Cliente não encontrado.» (esconde a existência, como a coluna «Esconde existência» do §9.1)
	Modulo string // chave de acesso_config.modo que liga o escopo («vendas», «clientes», «financeiro»)
	// usa diz quais arrays o sql referencia (usaFuncs, usaUsers); zero são os dois. Um marcador `$n` que o texto não usa faz o Postgres
	// recusar a consulta, então só o que o domínio usa vira argumento.
	usa uint8
	// sql monta a condição «o registro de a pertence a um dos funcionários (funcs) ou foi criado por um dos usuários (users)». funcs e
	// users são os marcadores dos dois arrays (`$3`); a em geral é o alias da tabela na consulta.
	sql func(a, funcs, users string) string
}

const (
	usaFuncs uint8 = 1 << iota
	usaUsers
)

// donoPedido: o vendedor do pedido, ou quem o lançou (cobre o balconista que lança para outro vendedor, §9.1).
func donoPedido(a, funcs, users string) string {
	return fmt.Sprintf("(%[1]s.vendedor_id = ANY(%[2]s::uuid[]) OR %[1]s.created_by = ANY(%[3]s::uuid[]))", a, funcs, users)
}

// donoVendedor: a coluna vendedor_id da própria tabela é um funcionário (comissão, meta, rota, visita). O alias traz a tabela.
func donoVendedor(a, funcs, _ string) string {
	return fmt.Sprintf("%s.vendedor_id = ANY(%s::uuid[])", a, funcs)
}

// donoCriador: quem lançou o registro (compra e cotação não têm comprador próprio: o criador é o dono, §9.1).
func donoCriador(a, _, users string) string {
	return fmt.Sprintf("%s.created_by = ANY(%s::uuid[])", a, users)
}

// donos é a tabela de donos dos domínios com escopo de registro. Domínio que não está aqui não tem predicado (Escopo devolve «sem
// restrição»).
var donos = map[Dominio]Dono{
	// cliente: a carteira (pessoas.vendedor_id). created_by cobre quem cadastrou o cliente: sem ele, o vendedor que acabou de cadastrar um
	// cliente sem vendedor receberia 404 no próprio cadastro.
	DomClientes:   {Tabela: "pessoas", Rotulo: "Cliente", Modulo: "clientes", sql: donoPedido},
	DomOrcamentos: {Tabela: "pedidos", Rotulo: "Orçamento", Modulo: "vendas", sql: donoPedido},
	DomVendas:     {Tabela: "pedidos", Rotulo: "Venda", Modulo: "vendas", sql: donoPedido},
	// devolução: herda o dono do pedido de origem.
	DomDevolucoes: {Tabela: "devolucoes", Rotulo: "Devolução", Modulo: "vendas", sql: func(a, funcs, users string) string {
		return fmt.Sprintf("EXISTS (SELECT 1 FROM pedidos esc_o WHERE esc_o.id = %[1]s.pedido_id AND %[2]s)", a, donoPedido("esc_o", funcs, users))
	}},
	// conta a receber: de venda, o dono do pedido; sem origem de venda, a carteira do cliente; e sempre quem a lançou.
	// PERM-06: os domínios restantes do §9.1. O padrão compat de cada um é o que a tela já decidia sozinha (regrasLegadas).
	// comissão: calculada dos pedidos (e dos fechamentos, que também têm vendedor_id); o dono é o vendedor.
	DomComissoes: {Tabela: "pedidos", Rotulo: "Comissão", Modulo: "vendas", usa: usaFuncs, sql: donoVendedor},
	DomMetas:     {Tabela: "metas_venda", Rotulo: "Meta", Modulo: "vendas", usa: usaFuncs, sql: donoVendedor},
	// agenda: o item é de um usuário (dono_id), não de um funcionário. Participar do item de outra pessoa continua valendo (agenda/service.go).
	DomAgenda: {Tabela: "agenda_itens", Rotulo: "Item da agenda", Modulo: "agenda", usa: usaUsers, sql: func(a, _, users string) string {
		return fmt.Sprintf("%s.dono_id = ANY(%s::uuid[])", a, users)
	}},
	DomEntregas: {Tabela: "entregas", Rotulo: "Carga", Modulo: "vendas", usa: usaFuncs, sql: func(a, funcs, _ string) string {
		return fmt.Sprintf("%s.entregador_id = ANY(%s::uuid[])", a, funcs)
	}},
	// rota e visita: o vendedor da rota (a visita grava o mesmo vendedor).
	DomVisitas: {Tabela: "rotas_visita", Rotulo: "Rota", Modulo: "rotas", usa: usaFuncs, sql: donoVendedor},
	// prospecção: o vendedor dono; created_by cobre quem registrou o ponto e ainda não tem vendedor (como o cliente cadastrado agora).
	DomProspeccao: {Tabela: "prospeccoes", Rotulo: "Prospecção", Modulo: "prospeccao", sql: func(a, funcs, users string) string {
		return fmt.Sprintf("(%[1]s.vendedor_id = ANY(%[2]s::uuid[]) OR %[1]s.criado_por = ANY(%[3]s::uuid[]))", a, funcs, users)
	}},
	// carteira do CRM: o cliente da minha carteira, ou que está numa rota minha ainda ativa (clienteVisivel, rotas/crm.go).
	DomCarteiraCRM: {Tabela: "pessoas", Rotulo: "Cliente", Modulo: "rotas", usa: usaFuncs, sql: func(a, funcs, _ string) string {
		return fmt.Sprintf(`(%[1]s.vendedor_id = ANY(%[2]s::uuid[]) OR EXISTS (SELECT 1 FROM rotas_visita_paradas esc_pa
			JOIN rotas_visita esc_r ON esc_r.id = esc_pa.rota_id WHERE esc_pa.pessoa_id = %[1]s.id AND esc_r.vendedor_id = ANY(%[2]s::uuid[]) AND esc_r.cancelada_em IS NULL))`, a, funcs)
	}},
	DomCompras:  {Tabela: "compras", Rotulo: "Compra", Modulo: "estoque", usa: usaUsers, sql: donoCriador},
	DomCotacoes: {Tabela: "cotacoes", Rotulo: "Cotação", Modulo: "estoque", usa: usaUsers, sql: donoCriador},
	DomReceber: {Tabela: "lancamentos", Rotulo: "Lançamento", Modulo: "financeiro", sql: func(a, funcs, users string) string {
		return fmt.Sprintf(`(%[1]s.created_by = ANY(%[3]s::uuid[]) OR CASE WHEN %[1]s.origem = 'venda' AND %[1]s.origem_id IS NOT NULL
			THEN EXISTS (SELECT 1 FROM pedidos esc_o WHERE esc_o.id = %[1]s.origem_id AND %[4]s)
			ELSE EXISTS (SELECT 1 FROM pessoas esc_c WHERE esc_c.id = %[1]s.pessoa_id AND esc_c.vendedor_id = ANY(%[2]s::uuid[])) END)`,
			a, funcs, users, donoPedido("esc_o", funcs, users))
	}},
}

// DonoDe devolve a descrição do dono do domínio (a tela de escopos e os testes leem).
func DonoDe(d Dominio) (Dono, bool) {
	x, ok := donos[d]
	return x, ok
}

// DominiosComEscopo lista os domínios que têm dono declarado, na ordem do §9.1.
func DominiosComEscopo() []Dominio {
	return []Dominio{DomClientes, DomOrcamentos, DomVendas, DomDevolucoes, DomReceber,
		DomComissoes, DomMetas, DomAgenda, DomEntregas, DomVisitas, DomProspeccao, DomCarteiraCRM, DomCompras, DomCotacoes}
}
