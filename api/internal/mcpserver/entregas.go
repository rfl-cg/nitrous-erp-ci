package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/entregas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type ListarEntregasIn struct {
	Dia          string `json:"dia,omitempty" jsonschema:"AAAA-MM-DD: cargas criadas, saídas ou com paradas concluídas nesse dia"`
	Status       string `json:"status,omitempty" jsonschema:"separando, pronta, em_rota, concluida ou cancelada"`
	EntregadorID string `json:"entregador_id,omitempty" jsonschema:"Funcionário que leva a carga. Vazio: o funcionário do usuário logado"`
	Ativas       bool   `json:"ativas,omitempty" jsonschema:"apenas as não concluídas"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type VendasParaEntregaIn struct {
	Busca         string `json:"busca,omitempty" jsonschema:"número da venda ou parte do nome do cliente"`
	HojeAtrasados bool   `json:"hoje_atrasados,omitempty" jsonschema:"apenas as vendas com prazo de entrega hoje ou vencido"`
	PrazoDe       string `json:"prazo_de,omitempty" jsonschema:"AAAA-MM-DD: prazo de entrega a partir deste dia"`
	PrazoAte      string `json:"prazo_ate,omitempty" jsonschema:"AAAA-MM-DD: prazo de entrega até este dia"`
	SemPrazo      bool   `json:"sem_prazo,omitempty" jsonschema:"apenas as vendas sem prazo de entrega"`
	Ordem         string `json:"ordem,omitempty" jsonschema:"numero (padrão), bairro, cidade ou prazo"`
	Pagina        int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type SugerirCargasIn struct {
	HojeAtrasados bool   `json:"hoje_atrasados,omitempty" jsonschema:"apenas as vendas com prazo de entrega hoje ou vencido"`
	PrazoDe       string `json:"prazo_de,omitempty" jsonschema:"AAAA-MM-DD"`
	PrazoAte      string `json:"prazo_ate,omitempty" jsonschema:"AAAA-MM-DD"`
	SemPrazo      bool   `json:"sem_prazo,omitempty" jsonschema:"apenas as vendas sem prazo de entrega"`
	VeiculoIDs    string `json:"veiculo_ids,omitempty" jsonschema:"ids dos veículos separados por vírgula; vazio: todos os ativos"`
}

type EntregaIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da entrega (a carga)"`
}

type SalvarSeparacaoIn struct {
	ID             string                                `json:"id" jsonschema:"id (uuid) da entrega (a carga)"`
	ConferidaPapel bool                                  `json:"conferida_papel,omitempty" jsonschema:"marca todos os itens como separados (já conferidos no papel)"`
	Itens          []entregas.SeparacaoLinhaEntregaInput `json:"itens,omitempty" maxItems:"1000" jsonschema:"linhas da separação (id da linha e quanto foi para o carro)"`
}

type AcompanhamentoEntregasIn struct {
	Dia string `json:"dia,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
}

type EditarVeiculoEntregaIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do veículo"`
	entregas.VeiculoEntregaInput
}

type ReordenarEntregaIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da entrega (a carga)"`
	entregas.RotaEntregaInput
}

// ParadaOrdemEntrega é a parada na resposta de reordenar_entrega: só a ordem e o número da venda, sem endereço, telefone nem ponto no mapa.
type ParadaOrdemEntrega struct {
	ParadaID    uuid.UUID `json:"parada_id"`
	NumeroVenda int64     `json:"numero_venda"`
	Ordem       int       `json:"ordem"`
	Status      string    `json:"status"`
}

type ReordenarEntregaOut struct {
	ID      uuid.UUID            `json:"id"`
	Numero  int64                `json:"numero"`
	Status  string               `json:"status"`
	Paradas []ParadaOrdemEntrega `json:"paradas"`
}

// ConfigEntregasOut é a configuração das entregas sem o modelo de endereço das peças do mapa, que só serve para a tela desenhar o mapa.
type ConfigEntregasOut struct {
	SituacaoEntregueID   *uuid.UUID                        `json:"situacao_entregue_id" jsonschema:"situação atribuída à venda na entrega (as automações da situação são executadas); vazio: a situação não é alterada"`
	SituacaoEntregueNome string                            `json:"situacao_entregue_nome"`
	Entregadores         []entregas.EntregadorContaEntrega `json:"entregadores" jsonschema:"o caixa de cada entregador: a conta que recebe o dinheiro e o Pix da porta"`
}

// addEntregas: entregas (LX-07). Lê cargas e as vendas que podem entrar numa carga; monta, separa e cancela cargas. A parte da rua (chegada,
// prova de entrega com foto e assinatura, recebimento na porta) é do entregador no aparelho e não existe aqui, de propósito.
// MCP-41: a paridade por operação deixa de fora, com o motivo em mcpparidade/dominios_test.go, sair, chegou, entregar, não entregue, adiar,
// desfazer, reprocessar, as imagens da prova e salvar a configuração.
func addEntregas(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	reordena := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}
	def(b, &mcp.Tool{Name: "listar_entregas", Description: "Lista as cargas de entrega com o andamento (paradas, entregues, devoluções, valores a receber e valores recebidos na entrega) e o resumo do dia.", Annotations: ro},
		func(ctx context.Context, in ListarEntregasIn) (entregas.PaginaCargasEntrega, error) {
			return d.Entregas.Listar(ctx, entregas.FiltroCargasEntrega{Dia: in.Dia, Status: in.Status, EntregadorID: in.EntregadorID, Ativas: in.Ativas, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "acompanhamento_entregas_do_dia", Description: "Acompanha as entregas do dia: cada carga com o andamento (entregues, pendentes, não entregues, percentual), atraso contra a rota prevista, a última movimentação do entregador e a linha do tempo de cada parada, mais o resumo do dia.", Annotations: ro},
		func(ctx context.Context, in AcompanhamentoEntregasIn) (entregas.Acompanhamento, error) {
			return d.Entregas.Acompanhamento(ctx, entregas.FiltroAcompanhamento{Dia: in.Dia})
		})
	def(b, &mcp.Tool{Name: "obter_entrega", Description: "Mostra uma carga de entrega: paradas na ordem da rota, o que foi separado de cada venda, o valor a receber, o que foi recebido e a situação de cada parada.", Annotations: ro},
		func(ctx context.Context, in EntregaIDIn) (entregas.CargaEntrega, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return entregas.CargaEntrega{}, err
			}
			return d.Entregas.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "lista_separacao_entrega", Description: "Lista de separação de uma carga: os itens de todas as vendas somados por produto (quantidade, unidade, o que já foi separado) e, por parada, em ordem inversa da rota (a última parada é carregada primeiro). Somente leitura; para marcar os itens carregados no veículo, use salvar_separacao_entrega.", Annotations: ro},
		func(ctx context.Context, in EntregaIDIn) (entregas.ListaSeparacaoEntrega, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return entregas.ListaSeparacaoEntrega{}, err
			}
			return d.Entregas.ListaSeparacao(ctx, id)
		})
	def(b, &mcp.Tool{Name: "vendas_para_entrega", Description: "Lista as vendas faturadas que ainda não foram entregues nem estão em outra carga (filtre pelo prazo de entrega: hoje e atrasadas, intervalo ou sem prazo; ordene por bairro ou cidade), com o saldo em dinheiro ou Pix que costuma ser recebido na porta.", Annotations: ro},
		func(ctx context.Context, in VendasParaEntregaIn) (entregas.PaginaElegiveisEntrega, error) {
			return d.Entregas.Elegiveis(ctx, entregas.FiltroElegiveis{Q: in.Busca, HojeAtrasados: in.HojeAtrasados, PrazoDe: in.PrazoDe, PrazoAte: in.PrazoAte, SemPrazo: in.SemPrazo, Ordem: in.Ordem, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "listar_veiculos_entrega", Description: "Lista os veículos das entregas: placa, descrição, entregador padrão e se está ativo.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (entregas.ListaVeiculosEntrega, error) {
			return d.Entregas.ListarVeiculos(ctx)
		})
	def(b, &mcp.Tool{Name: "sugerir_cargas_do_dia", Description: "Sugere as cargas do dia sem criar registros: as vendas elegíveis (mesmos filtros de vendas_para_entrega) agrupadas por região (bairro e cidade; o ponto do cliente no mapa, quando há), uma carga por veículo ativo com o entregador padrão. Sem limite de capacidade nem janela de horário. Se `truncado` for verdadeiro, apenas as primeiras vendas foram incluídas (total_elegiveis informa o total): refine os filtros (período, bairro) e solicite novamente. Ajuste a divisão, se necessário, e use criar_cargas.", Annotations: ro},
		func(ctx context.Context, in SugerirCargasIn) (entregas.CargasSugeridas, error) {
			return d.Entregas.SugerirCargas(ctx, entregas.FiltroSugerirCargas{HojeAtrasados: in.HojeAtrasados, PrazoDe: in.PrazoDe, PrazoAte: in.PrazoAte, SemPrazo: in.SemPrazo, VeiculoIDs: in.VeiculoIDs})
		})
	def(b, &mcp.Tool{Name: "criar_cargas", Description: "Cria de uma vez as cargas do dia (todas ou nenhuma), cada uma com veículo, entregador (padrão do veículo se omitido) e as vendas na ordem. Use o resultado de sugerir_cargas_do_dia, ajustado ou não. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in entregas.CargasDoDiaInput) (entregas.CargasCriadas, error) {
			return d.Entregas.CriarCargasDoDia(ctx, in)
		})
	def(b, &mcp.Tool{Name: "criar_entrega", Description: "Monta uma carga de entrega com vendas faturadas (use vendas_para_entrega), na ordem da rota. O entregador que recebe na porta precisa ter caixa definido. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in entregas.CargaEntregaInput) (entregas.CargaEntrega, error) {
			return d.Entregas.Criar(ctx, in)
		})
	def(b, &mcp.Tool{Name: "salvar_separacao_entrega", Description: "Registra os itens carregados no veículo (valores absolutos: repetir é seguro) ou marca todos como conferidos no papel. Não altera a venda. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarSeparacaoIn) (entregas.CargaEntrega, error) {
			id, err := uidDeRegistro(in.ID) // MCP-70
			if err != nil {
				return entregas.CargaEntrega{}, err
			}
			return d.Entregas.Separar(ctx, id, entregas.SeparacaoEntregaInput{ConferidaPapel: in.ConferidaPapel, Itens: in.Itens})
		})
	def(b, &mcp.Tool{Name: "otimizar_rota_entrega", Description: "Otimiza a rota de uma carga: a melhor ordem das paradas a partir da loja, com km, minutos e a chegada prevista de cada parada (repetir reotimiza). Paradas não localizadas no mapa ficam no final. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in EntregaIDIn) (entregas.CargaEntrega, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return entregas.CargaEntrega{}, err
			}
			return d.Entregas.Otimizar(ctx, id)
		})
	def(b, &mcp.Tool{Name: "cancelar_entrega", Description: "Cancela uma carga sem entregas feitas (as vendas voltam a poder entrar em outra carga). Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in EntregaIDIn) (entregas.CargaEntrega, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return entregas.CargaEntrega{}, err
			}
			return d.Entregas.Cancelar(ctx, id)
		})
	def(b, &mcp.Tool{Name: "criar_veiculo_entrega", Description: "Cadastra um veículo das entregas (placa única, descrição, entregador padrão opcional). Placa repetida volta erro no campo placa. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in entregas.VeiculoEntregaInput) (entregas.VeiculoEntrega, error) {
			return d.Entregas.CriarVeiculo(ctx, in)
		})
	def(b, &mcp.Tool{Name: "editar_veiculo_entrega", Description: "Edita um veículo das entregas (envie todos os campos: placa, descrição, entregador padrão e se está ativo). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in EditarVeiculoEntregaIn) (entregas.VeiculoEntrega, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return entregas.VeiculoEntrega{}, err
			}
			return d.Entregas.EditarVeiculo(ctx, id, in.VeiculoEntregaInput)
		})
	def(b, &mcp.Tool{Name: "remover_veiculo_entrega", Description: "Remove um veículo das entregas (as cargas antigas mantêm a placa). Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in EntregaIDIn) (map[string]bool, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return nil, err
			}
			if err := d.Entregas.RemoverVeiculo(ctx, id); err != nil {
				return nil, err
			}
			return map[string]bool{"removido": true}, nil
		})
	def(b, &mcp.Tool{Name: "ver_config_entregas", Description: "Mostra a configuração das entregas: a situação atribuída à venda na entrega (as automações da situação são executadas) e o caixa de cada entregador (a conta que recebe o dinheiro e o Pix da porta). Somente leitura; a configuração é alterada pela tela. Os avisos ao cliente estão em obter_avisos_entregas. A permissão é a do dono da chave (vendas.entregas.ver).", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ConfigEntregasOut, error) {
			c, err := d.Entregas.ObterConfig(ctx)
			if err != nil {
				return ConfigEntregasOut{}, err
			}
			return ConfigEntregasOut{SituacaoEntregueID: c.SituacaoEntregueID, SituacaoEntregueNome: c.SituacaoEntregueNome, Entregadores: c.Entregadores}, nil
		})
	def(b, &mcp.Tool{Name: "reordenar_entrega", Description: "Altera a ordem das paradas de uma carga de entrega: envie TODAS as paradas da carga (ids de obter_entrega), cada uma uma vez, na nova ordem. Aplica-se a carga ainda não despachada ou em rota; recusa a carga concluída ou cancelada. A ordem nova invalida a rota otimizada (execute otimizar_rota_entrega para recalcular). Repetir a mesma ordem é seguro. Devolve só a ordem das paradas (sem endereço nem telefone). A permissão é a do dono da chave: precisa de vendas.entregas.criar (incluída no mcp:write); entregas.editar, destinada a quem apenas entrega as próprias cargas, não está incluída em nenhum escopo MCP. Requer escopo mcp:write.", Annotations: reordena},
		func(ctx context.Context, in ReordenarEntregaIn) (ReordenarEntregaOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ReordenarEntregaOut{}, err
			}
			c, err := d.Entregas.Reordenar(ctx, id, in.RotaEntregaInput)
			if err != nil {
				return ReordenarEntregaOut{}, err
			}
			out := ReordenarEntregaOut{ID: c.ID, Numero: c.Numero, Status: c.Status, Paradas: make([]ParadaOrdemEntrega, 0, len(c.Paradas))}
			for _, p := range c.Paradas {
				out.Paradas = append(out.Paradas, ParadaOrdemEntrega{ParadaID: p.ID, NumeroVenda: p.NumeroVenda, Ordem: p.Ordem, Status: p.Status})
			}
			return out, nil
		})
	def(b, &mcp.Tool{Name: "obter_avisos_entregas", Description: "Mostra os avisos ao cliente das entregas (WhatsApp «saiu para entrega» e «entregue»): se estão ativados, o texto, o texto padrão e as variáveis.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (entregas.AvisosEntrega, error) {
			return d.Entregas.ObterAvisos(ctx)
		})
	def(b, &mcp.Tool{Name: "salvar_avisos_entregas", Description: "Ativa ou desativa os avisos ao cliente das entregas e edita o texto (envie os quatro campos). Não envia mensagem agora: os avisos são enviados nas próximas saídas e entregas. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in entregas.AvisosEntregaInput) (entregas.AvisosEntrega, error) {
			return d.Entregas.SalvarAvisos(ctx, in)
		})
}
