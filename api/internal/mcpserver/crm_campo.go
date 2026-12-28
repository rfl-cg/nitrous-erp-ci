package mcpserver

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/rotas"
)

// campo-54: o que faltava no CRM de campo para um agente (frequência de visita, etapas do funil, edição e exclusão de
// oportunidade, campanhas de execução e visitas do dia). Cada ferramenta chama o mesmo service das rotas /crm-campo/…:
// mesmas permissões e regras; as escritas seguem a classe «vendas_compras», como as vizinhas.

func init() {
	e := func(risco, nome, titulo string) {
		catalogoEscritas[nome] = aprovacaomcp.Escrita{Nome: nome, Classe: "vendas_compras", Risco: risco, Titulo: titulo}
	}
	e(aprovacaomcp.RiscoBaixo, "definir_frequencia_visita", "Definir a frequência de visita de um cliente")
	e(aprovacaomcp.RiscoMedio, "remover_frequencia_visita", "Remover um cliente do roteiro automático")
	e(aprovacaomcp.RiscoBaixo, "aplicar_sugestoes_frequencia_visita", "Atribuir a frequência sugerida aos clientes da carteira sem frequência")
	e(aprovacaomcp.RiscoMedio, "criar_etapa_oportunidade", "Criar uma etapa do funil de oportunidades")
	e(aprovacaomcp.RiscoMedio, "salvar_etapa_oportunidade", "Alterar uma etapa do funil de oportunidades")
	e(aprovacaomcp.RiscoMedio, "excluir_etapa_oportunidade", "Excluir uma etapa do funil que nunca teve oportunidade")
	e(aprovacaomcp.RiscoMedio, "atualizar_oportunidade", "Alterar uma oportunidade aberta")
	e(aprovacaomcp.RiscoMedio, "excluir_oportunidade", "Excluir uma oportunidade")
	e(aprovacaomcp.RiscoMedio, "vincular_pedido_oportunidade", "Vincular um pedido à oportunidade ganha")
	e(aprovacaomcp.RiscoBaixo, "criar_campanha_execucao", "Criar uma campanha de execução no ponto de venda")
	e(aprovacaomcp.RiscoMedio, "salvar_campanha_execucao", "Alterar uma campanha de execução no ponto de venda")
	e(aprovacaomcp.RiscoMedio, "excluir_campanha_execucao", "Excluir uma campanha de execução")
	e(aprovacaomcp.RiscoBaixo, "adicionar_visita_roteiro", "Incluir uma visita num dia do roteiro")
	e(aprovacaomcp.RiscoBaixo, "reordenar_visitas_roteiro", "Alterar a ordem das visitas de um dia")
	e(aprovacaomcp.RiscoBaixo, "otimizar_roteiro_dia", "Otimizar no mapa a ordem das visitas de um dia")
	exigePermissaoParaPedir(rotas.PermEditar, "definir_frequencia_visita", "remover_frequencia_visita", "aplicar_sugestoes_frequencia_visita",
		"criar_etapa_oportunidade", "salvar_etapa_oportunidade", "excluir_etapa_oportunidade",
		"criar_campanha_execucao", "salvar_campanha_execucao", "excluir_campanha_execucao")
	exigePermissaoParaPedir(rotas.PermVisitar+"|"+rotas.PermEditar, "atualizar_oportunidade", "excluir_oportunidade", "vincular_pedido_oportunidade",
		"adicionar_visita_roteiro", "reordenar_visitas_roteiro", "otimizar_roteiro_dia")
}

type ListarFrequenciasIn struct {
	VendedorID    string `json:"vendedor_id,omitempty" jsonschema:"a carteira deste vendedor (id); vazio: todos"`
	Q             string `json:"q,omitempty" jsonschema:"nome ou CPF/CNPJ"`
	SemFrequencia bool   `json:"sem_frequencia,omitempty" jsonschema:"apenas os clientes ainda sem frequência"`
	Pagina        int    `json:"pagina,omitempty" jsonschema:"página (começa em 1; 200 por página)"`
}

type DefinirFrequenciaIn struct {
	ClienteID  string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	Frequencia string `json:"frequencia" jsonschema:"semanal, quinzenal ou mensal"`
	DiaSemana  *int   `json:"dia_semana,omitempty" jsonschema:"1 = segunda … 6 = sábado; vazio: o roteiro escolhe o dia mais leve"`
}

type ClienteVisitaIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
}

type AplicarSugestoesVisitaIn struct {
	VendedorID string `json:"vendedor_id" jsonschema:"id (uuid) do vendedor dono da carteira"`
}

type EtapaOportunidadeIn struct {
	Nome           string                `json:"nome" jsonschema:"nome da etapa (até 40 caracteres)"`
	Cor            string                `json:"cor,omitempty" jsonschema:"info, warning, success, danger, neutral ou accent"`
	Probabilidade  *int                  `json:"probabilidade,omitempty" jsonschema:"chance padrão de fechar, em %"`
	Ordem          *int                  `json:"ordem,omitempty" jsonschema:"posição entre as etapas abertas; vazio: no fim (ao criar) ou mantém a atual"`
	Ativa          *bool                 `json:"ativa,omitempty" jsonschema:"false desativa (apenas etapa aberta sem oportunidades)"`
	CamposExigidos []uuid.UUID           `json:"campos_exigidos,omitempty" maxItems:"100" jsonschema:"ids de campos extras exigidos para entrar na etapa; ausente = não altera; [] = nenhum"`
	Checklist      []rotas.ItemExigencia `json:"checklist,omitempty" maxItems:"20" jsonschema:"itens que o vendedor confirma (informe o id para manter); ausente = não altera; [] = nenhum"`
}

type SalvarEtapaOportunidadeIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da etapa (veja listar_etapas_oportunidade)"`
	EtapaOportunidadeIn
}

func (in EtapaOportunidadeIn) entrada() rotas.EtapaOportInput {
	return rotas.EtapaOportInput{Nome: in.Nome, Cor: in.Cor, Probabilidade: in.Probabilidade, Ordem: in.Ordem, Ativa: in.Ativa, CamposExigidos: in.CamposExigidos, Checklist: in.Checklist}
}

// AtualizarOportunidadeIn: o campo que não vier fica como está.
type AtualizarOportunidadeIn struct {
	ID            string         `json:"id" jsonschema:"id (uuid) da oportunidade"`
	Titulo        *string        `json:"titulo,omitempty" jsonschema:"nome do negócio"`
	Valor         *string        `json:"valor,omitempty" jsonschema:"valor esperado em reais"`
	Probabilidade *int           `json:"probabilidade,omitempty" jsonschema:"chance de fechar em %"`
	Previsao      *string        `json:"previsao,omitempty" jsonschema:"AAAA-MM-DD; texto vazio remove"`
	ProximaAcao   *string        `json:"proxima_acao,omitempty" jsonschema:"o que fazer em seguida"`
	ProximaAcaoEm *string        `json:"proxima_acao_em,omitempty" jsonschema:"AAAA-MM-DD; texto vazio remove"`
	Observacoes   *string        `json:"observacoes,omitempty" jsonschema:"anotações sobre o negócio"`
	CamposExtras  map[string]any `json:"campos_extras,omitempty" jsonschema:"campos personalizados (id do campo → valor); ausente = não altera"`
	Versao        *time.Time     `json:"versao,omitempty" jsonschema:"o atualizada_em lido em ver_oportunidade: recusa a alteração se o negócio mudou desde então"`
}

// sobre aplica o que veio por cima do registro atual: o service grava o registro inteiro.
func (in AtualizarOportunidadeIn) sobre(o rotas.Oportunidade) rotas.OportunidadeInput {
	texto := func(novo *string, atual string) string {
		if novo != nil {
			return *novo
		}
		return atual
	}
	prob := &o.Probabilidade
	if in.Probabilidade != nil {
		prob = in.Probabilidade
	}
	e := rotas.OportunidadeInput{Titulo: texto(in.Titulo, o.Titulo), ClienteID: o.ClienteID, Valor: texto(in.Valor, o.Valor), Probabilidade: prob,
		Previsao: o.Previsao, ProximaAcao: texto(in.ProximaAcao, o.ProximaAcao), ProximaAcaoEm: o.ProximaAcaoEm,
		Observacoes: texto(in.Observacoes, o.Observacoes), CamposExtras: in.CamposExtras, Versao: in.Versao}
	if in.Previsao != nil {
		e.Previsao = in.Previsao
	}
	if in.ProximaAcaoEm != nil {
		e.ProximaAcaoEm = in.ProximaAcaoEm
	}
	return e
}

type VincularPedidoOportunidadeIn struct {
	ID       string `json:"id" jsonschema:"id (uuid) da oportunidade ganha"`
	PedidoID string `json:"pedido_id" jsonschema:"id (uuid) do orçamento ou venda do mesmo cliente"`
}

type ListarCampanhasExecIn struct {
	Vigentes bool `json:"vigentes,omitempty" jsonschema:"apenas as ativas e dentro do período"`
}

type CampanhasExecOut struct {
	Campanhas []rotas.CampanhaExec `json:"campanhas"`
}

type CampanhaExecMCPIn struct {
	Nome   string                `json:"nome" jsonschema:"nome da campanha (até 60 caracteres)"`
	Ativa  *bool                 `json:"ativa,omitempty" jsonschema:"vazio: ativa"`
	Inicio *string               `json:"inicio,omitempty" jsonschema:"AAAA-MM-DD"`
	Fim    *string               `json:"fim,omitempty" jsonschema:"AAAA-MM-DD"`
	Itens  []rotas.ItemExecInput `json:"itens" maxItems:"40" jsonschema:"o checklist na ordem da tela; tipo presenca, preco, numero, escolha ou sim_nao. Item removido da lista é desativado"`
}

type SalvarCampanhaExecIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da campanha (veja listar_campanhas_execucao)"`
	CampanhaExecMCPIn
}

func (in CampanhaExecMCPIn) entrada() rotas.CampanhaExecInput {
	return rotas.CampanhaExecInput{Nome: in.Nome, Ativa: in.Ativa, Inicio: in.Inicio, Fim: in.Fim, Itens: in.Itens}
}

type AdicionarVisitaRoteiroIn struct {
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor; vazio: o dono da chave"`
	Data       string `json:"data" jsonschema:"AAAA-MM-DD, igual ou posterior a hoje"`
	ClienteID  string `json:"cliente_id" jsonschema:"id (uuid) do cliente da carteira"`
	Posicao    string `json:"posicao,omitempty" jsonschema:"melhor (onde a rota anda menos, padrão) ou fim"`
}

type ReordenarVisitasRoteiroIn struct {
	RotaID     string   `json:"rota_id" jsonschema:"id (uuid) da rota do dia (rota_id em ver_roteiro_semana)"`
	ClienteIDs []string `json:"cliente_ids" maxItems:"100" jsonschema:"todos os clientes da rota, na nova ordem; as visitas já feitas continuam no começo"`
}

type RotaDiaIn struct {
	RotaID string `json:"rota_id" jsonschema:"id (uuid) da rota do dia (rota_id em ver_roteiro_semana)"`
}

func diaSemDadosPessoais(d rotas.DiaRoteiro) rotas.DiaRoteiro {
	return roteiroSemDadosPessoais(rotas.RoteiroSemana{Dias: []rotas.DiaRoteiro{d}}).Dias[0]
}

func addCRMCampo(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escreve := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}

	def(b, &mcp.Tool{Name: "listar_frequencias_visita", Description: "Os clientes da carteira com a frequência de visita (semanal, quinzenal, mensal) e a sugerida pelo histórico de compras. Exige rotas.ver ou rotas.editar.", Annotations: ro},
		func(ctx context.Context, in ListarFrequenciasIn) (rotas.PaginaFrequencias, error) {
			return d.Rotas.ListarFrequencias(ctx, rotas.FiltroFrequencias{VendedorID: in.VendedorID, Q: in.Q, SemFrequencia: in.SemFrequencia, Page: orDefault(in.Pagina, 1), PerPage: 200})
		}, exigeAcao("rotas.ver|rotas.editar"))
	def(b, &mcp.Tool{Name: "definir_frequencia_visita", Description: "Define a frequência de visita de um cliente (semanal, quinzenal ou mensal) e, opcionalmente, o dia da semana (sem dia_semana, o dia já definido é removido). Exige rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in DefinirFrequenciaIn) (rotas.FrequenciaCliente, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return rotas.FrequenciaCliente{}, err
			}
			return d.Rotas.DefinirFrequencia(ctx, id, rotas.FrequenciaInput{Frequencia: in.Frequencia, DiaSemana: in.DiaSemana})
		}, exigeAcao("rotas.editar"))
	def(b, &mcp.Tool{Name: "remover_frequencia_visita", Description: "Remove o cliente do roteiro automático (as visitas já geradas continuam). Exige rotas.editar.", Annotations: destrutiva},
		func(ctx context.Context, in ClienteVisitaIn) (ExcluidoOut, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Rotas.RemoverFrequencia(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: id.String()}, nil
		}, exigeAcao("rotas.editar"))
	def(b, &mcp.Tool{Name: "aplicar_sugestoes_frequencia_visita", Description: "Dá a frequência sugerida (pelo histórico de compras) aos clientes da carteira do vendedor que ainda não têm uma. Exige rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in AplicarSugestoesVisitaIn) (rotas.AplicarSugestoesSaida, error) {
			id, err := uid(in.VendedorID, "vendedor_id")
			if err != nil {
				return rotas.AplicarSugestoesSaida{}, err
			}
			return d.Rotas.AplicarSugestoes(ctx, rotas.AplicarSugestoesInput{VendedorID: id})
		}, exigeAcao("rotas.editar"))

	def(b, &mcp.Tool{Name: "criar_etapa_oportunidade", Description: "Cria uma etapa aberta no funil de oportunidades. Exige rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in EtapaOportunidadeIn) (rotas.EtapaOport, error) {
			return d.Rotas.CriarEtapaOport(ctx, in.entrada())
		}, exigeAcao("rotas.editar"))
	def(b, &mcp.Tool{Name: "salvar_etapa_oportunidade", Description: "Altera nome, cor, probabilidade, posição, situação ou exigências de uma etapa do funil; os campos omitidos são mantidos (o nome é obrigatório). Exige rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in SalvarEtapaOportunidadeIn) (rotas.EtapaOport, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return rotas.EtapaOport{}, err
			}
			return d.Rotas.SalvarEtapaOport(ctx, id, in.entrada())
		}, exigeAcao("rotas.editar"))
	def(b, &mcp.Tool{Name: "excluir_etapa_oportunidade", Description: "Exclui uma etapa aberta que nunca teve oportunidade. Exige rotas.editar.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Rotas.ApagarEtapaOport(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: id.String()}, nil
		}, exigeAcao("rotas.editar"))

	def(b, &mcp.Tool{Name: "ver_oportunidade", Description: "Uma oportunidade com todos os campos. O vendedor (rotas.visitar) vê apenas as dele.", Annotations: ro},
		func(ctx context.Context, in IDIn) (rotas.Oportunidade, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			return d.Rotas.VerOportunidade(ctx, id)
		}, exigeAcao("rotas.visitar|rotas.ver|rotas.editar"))
	def(b, &mcp.Tool{Name: "atualizar_oportunidade", Description: "Altera uma oportunidade aberta (título, valor, probabilidade, previsão, próxima ação, observações, campos personalizados); os campos omitidos são mantidos. Para alterar a etapa, use mover_oportunidade. Exige rotas.visitar (a própria) ou rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in AtualizarOportunidadeIn) (rotas.Oportunidade, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			return d.Rotas.AlterarOportunidade(ctx, id, in.sobre)
		}, exigeAcao("rotas.visitar|rotas.editar"))
	def(b, &mcp.Tool{Name: "excluir_oportunidade", Description: "Exclui uma oportunidade. Exige rotas.visitar (a própria) ou rotas.editar.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Rotas.ApagarOportunidade(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: id.String()}, nil
		}, exigeAcao("rotas.visitar|rotas.editar"))
	def(b, &mcp.Tool{Name: "vincular_pedido_oportunidade", Description: "Vincula à oportunidade ganha o orçamento ou a venda do mesmo cliente que nasceu dela. Exige rotas.visitar (a própria) ou rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in VincularPedidoOportunidadeIn) (rotas.Oportunidade, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			ped, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			return d.Rotas.VincularPedidoOportunidade(ctx, id, rotas.VincularPedidoInput{PedidoID: ped})
		}, exigeAcao("rotas.visitar|rotas.editar"))

	def(b, &mcp.Tool{Name: "listar_campanhas_execucao", Description: "As campanhas de execução no ponto de venda com o checklist e a pesquisa de cada uma (o vendedor vê apenas as vigentes).", Annotations: ro},
		func(ctx context.Context, in ListarCampanhasExecIn) (CampanhasExecOut, error) {
			c, err := d.Rotas.CampanhasExec(ctx, in.Vigentes)
			return CampanhasExecOut{Campanhas: c}, err
		}, exigeAcao("rotas.visitar|rotas.ver|rotas.editar"))
	def(b, &mcp.Tool{Name: "criar_campanha_execucao", Description: "Cria uma campanha de execução no ponto de venda com o checklist de presença e a pesquisa rápida. Exige rotas.editar.", Annotations: escreve},
		func(ctx context.Context, in CampanhaExecMCPIn) (rotas.CampanhaExec, error) {
			return d.Rotas.CriarCampanhaExec(ctx, in.entrada())
		}, exigeAcao("rotas.editar"))
	def(b, &mcp.Tool{Name: "salvar_campanha_execucao", Description: "Salva a campanha completa e a lista de itens (na ordem da tela). Para manter um item, informe o id dele; item fora da lista é desativado. Sem inicio ou fim, o período salvo é removido. Exige rotas.editar.", Annotations: destrutiva},
		func(ctx context.Context, in SalvarCampanhaExecIn) (rotas.CampanhaExec, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return rotas.CampanhaExec{}, err
			}
			return d.Rotas.SalvarCampanhaExec(ctx, id, in.entrada())
		}, exigeAcao("rotas.editar"))
	def(b, &mcp.Tool{Name: "excluir_campanha_execucao", Description: "Exclui uma campanha de execução; as execuções já feitas são mantidas. Exige rotas.editar.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Rotas.ApagarCampanhaExec(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: id.String()}, nil
		}, exigeAcao("rotas.editar"))

	def(b, &mcp.Tool{Name: "adicionar_visita_roteiro", Description: "Inclui a visita a um cliente num dia do roteiro, na melhor posição ou no fim. Para o dono da chave (rotas.visitar) ou, de outro vendedor, com rotas.editar. Sem coordenadas, endereço nem telefone na resposta.", Annotations: escreve},
		func(ctx context.Context, in AdicionarVisitaRoteiroIn) (rotas.DiaRoteiro, error) {
			cli, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			vend, err := uidPonteiro(in.VendedorID, "vendedor_id")
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			r, err := d.Rotas.AdicionarVisita(ctx, rotas.AdicionarVisitaInput{VendedorID: vend, Data: in.Data, ClienteID: cli, Posicao: in.Posicao})
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			return diaSemDadosPessoais(r), nil
		}, exigeAcao("rotas.visitar|rotas.editar"))
	def(b, &mcp.Tool{Name: "reordenar_visitas_roteiro", Description: "Altera a ordem das visitas de um dia do roteiro. Envie todos os clientes da rota na nova ordem.", Annotations: escreve},
		func(ctx context.Context, in ReordenarVisitasRoteiroIn) (rotas.DiaRoteiro, error) {
			rota, err := uid(in.RotaID, "rota_id")
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			ids := make([]uuid.UUID, len(in.ClienteIDs))
			for i, s := range in.ClienteIDs {
				if ids[i], err = uid(s, "cliente_ids"); err != nil {
					return rotas.DiaRoteiro{}, err
				}
			}
			r, err := d.Rotas.ReordenarRota(ctx, rota, rotas.OrdemRotaInput{ClienteIDs: ids})
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			return diaSemDadosPessoais(r), nil
		}, exigeAcao("rotas.visitar|rotas.editar"))
	def(b, &mcp.Tool{Name: "otimizar_roteiro_dia", Description: "Ordena as visitas pendentes de um dia do roteiro pelo melhor trajeto no mapa.", Annotations: escreve},
		func(ctx context.Context, in RotaDiaIn) (rotas.DiaRoteiro, error) {
			rota, err := uid(in.RotaID, "rota_id")
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			r, err := d.Rotas.OtimizarRota(ctx, rota)
			if err != nil {
				return rotas.DiaRoteiro{}, err
			}
			return diaSemDadosPessoais(r), nil
		}, exigeAcao("rotas.visitar|rotas.editar"))
}
