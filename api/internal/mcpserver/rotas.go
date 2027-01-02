package mcpserver

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/rotas"
	"nitrous/api/internal/vendas"
)

// LX-05: rotas de visita. Leitura e escrita chamam o mesmo service da API. Coordenadas, endereço e telefone são dado pessoal e
// NUNCA saem pelo MCP (o assistente interno usa estas mesmas ferramentas de leitura e mandaria tudo a um provedor de IA).

type ListarRotasVisitaIn struct {
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD (padrão: o mesmo dia de «de»)"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja (padrão: a loja atual)"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor (funcionário)"`
}

type RotaIDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da rota de visita"`
}

type VisitasContestadasIn struct {
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: 30 dias atrás)"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"Padrão: a loja atual"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor; vazio: todos"`
	Situacao   string `json:"situacao,omitempty" jsonschema:"pendentes (padrão), decididas ou todas"`
}

// RotaVisitaOut é a rota do MCP (sem dados pessoais), mais o aviso de lista cortada no teto (as visitas do dia).
type RotaVisitaOut struct {
	rotas.RotaVisita
	AvisoTeto
}

// RotaCampoOut é a rota do vendedor no MCP (sem dados pessoais), mais o aviso de lista cortada no teto (as visitas de cada dia).
type RotaCampoOut struct {
	rotas.RotaCampo
	AvisoTeto
}

type MinhaRotaIn struct {
	Data string `json:"data,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	Dias int    `json:"dias,omitempty" jsonschema:"quantos dias a partir da data (1 a 14; padrão 1)"`
}

type SugerirOrdemRotaIn struct {
	ClienteIDs []string `json:"cliente_ids" maxItems:"100" jsonschema:"ids (uuid) dos clientes da rota; o primeiro continua primeiro"`
}

type MontarRotaIn struct {
	VendedorID     string   `json:"vendedor_id" jsonschema:"id (uuid) do vendedor (funcionário)"`
	Data           string   `json:"data" jsonschema:"AAAA-MM-DD"`
	Nome           string   `json:"nome,omitempty" jsonschema:"nome da rota"`
	ClienteIDs     []string `json:"cliente_ids" minItems:"1" maxItems:"100" jsonschema:"ids (uuid) dos clientes, na ordem da visita"`
	LojaID         string   `json:"loja_id,omitempty" jsonschema:"padrão: a loja atual"`
	RepetirSemanas int      `json:"repetir_semanas,omitempty" minimum:"0" maximum:"12" jsonschema:"repete a mesma rota nos próximos N dias iguais da semana (0 a 12)"`
}

type JulgarVisitaIn struct {
	ID         string `json:"id" jsonschema:"id (uuid) da visita contestada"`
	Decisao    string `json:"decisao" jsonschema:"aceitar ou manter"`
	Observacao string `json:"observacao,omitempty" jsonschema:"motivo do julgamento, opcional"`
}

type RegistrarVisitaIn struct {
	ID              string `json:"id,omitempty" jsonschema:"id (uuid) da visita; vazio gera um novo. Repetir o mesmo id não duplica"`
	ClienteID       string `json:"cliente_id" jsonschema:"id (uuid) do cliente visitado"`
	Quando          string `json:"quando,omitempty" jsonschema:"data e hora do check-in (RFC 3339; padrão: agora)"`
	Resultado       string `json:"resultado" jsonschema:"pedido ou sem_pedido"`
	MotivoSemPedido string `json:"motivo_sem_pedido,omitempty" jsonschema:"obrigatório quando o resultado é sem_pedido"`
	Justificativa   string `json:"justificativa,omitempty" jsonschema:"motivo da visita contestada ou não realizada"`
}

// MCP-40: o resto das rotas de visita (carteira para montar, configuração, editar e cancelar) e o modo campo (regras, configuração,
// conferência do pedido e perfis de percentuais; o catálogo já é consultar_catalogo_campo).

type ClientesParaRotaIn struct {
	VendedorID    string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor: apenas a carteira dele (vazio: todos os clientes)"`
	Q             string `json:"q,omitempty" jsonschema:"nome, razão social ou CPF/CNPJ"`
	Cidade        string `json:"cidade,omitempty" jsonschema:"apenas os clientes desta cidade"`
	Bairro        string `json:"bairro,omitempty" jsonschema:"apenas os clientes deste bairro"`
	SemCompraDias int    `json:"sem_compra_dias,omitempty" jsonschema:"apenas quem não compra há mais de N dias, ou nunca comprou (0 a 3650)"`
	EmRisco       bool   `json:"em_risco,omitempty" jsonschema:"true: apenas a carteira em risco (sem compra há mais de 60 dias)"`
	Pagina        int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina     int    `json:"por_pagina,omitempty" jsonschema:"clientes por página (padrão 50, máximo 200)"`
}

type ParadaRotaIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	Minutos   int    `json:"minutos,omitempty" minimum:"5" maximum:"480" jsonschema:"tempo previsto na visita, de 5 a 480 (padrão 30)"`
}

type EditarRotaVisitaIn struct {
	ID          string         `json:"id" jsonschema:"id (uuid) da rota de visita (veja listar_rotas_visita)"`
	Nome        string         `json:"nome,omitempty" jsonschema:"nome da rota (vazio remove o nome)"`
	Paradas     []ParadaRotaIn `json:"paradas" minItems:"1" maxItems:"100" jsonschema:"a lista inteira de clientes, na nova ordem; clientes removidos da lista perdem a parada (as visitas já feitas são mantidas)"`
	KmPrevisto  *float64       `json:"km_previsto,omitempty" minimum:"0" maximum:"10000" jsonschema:"km previstos; omitido remove o previsto, como na tela (reenvie o valor retornado em ver_rota_visita)"`
	MinPrevisto *int           `json:"min_previsto,omitempty" minimum:"0" maximum:"20000" jsonschema:"minutos previstos; omitido remove o previsto, como na tela"`
}

type CancelarRotaVisitaOut struct {
	Cancelada bool   `json:"cancelada"`
	ID        string `json:"id"`
}

// ClientesParaRotaOut é a carteira do MCP, sem endereço nem coordenadas dos clientes.
type ClientesParaRotaOut = rotas.PaginaClientesRota

type ConferirPedidoCampoOut = vendas.ConferenciaCampo

// PerfisPercentuaisOut envolve a lista (a resposta de uma ferramenta é sempre um objeto).
type PerfisPercentuaisOut = ItensOut[relatorios.PerfilPercentuais]

func uuidsDe(campo string, ss []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(ss))
	for _, s := range ss {
		//uid:ok erro por campo (apperr.Invalid) com «Identificador inválido: <valor>» e o campo vindo do chamador
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, apperr.Invalid(map[string]string{campo: "Identificador inválido: " + s})
		}
		out = append(out, id)
	}
	return out, nil
}

// semDadosPessoais tira da visita a posição exata (o resto da prova, como a distância, fica).
func semDadosPessoais(v rotas.VisitaRegistro) rotas.VisitaRegistro {
	v.Lat, v.Lng = nil, nil
	return v
}

func rotaSemDadosPessoais(r rotas.RotaVisita) rotas.RotaVisita {
	ps := make([]rotas.ParadaRotaVisita, len(r.Paradas))
	for i, p := range r.Paradas {
		p.Lat, p.Lng, p.Endereco, p.Telefone = nil, nil, "", ""
		ps[i] = p
	}
	r.Paradas = ps
	vs := make([]rotas.VisitaRegistro, len(r.Visitas))
	for i, v := range r.Visitas {
		vs[i] = semDadosPessoais(v)
	}
	r.Visitas = vs
	return r
}

type RoteiroSemanaIn struct {
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor; vazio: o dono da chave (rotas.visitar). Outro vendedor exige rotas.ver"`
	Semana     string `json:"semana,omitempty" jsonschema:"AAAA-MM-DD de qualquer dia da semana (padrão: hoje)"`
}

type GerarRoteiroIn struct {
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor; vazio: o dono da chave. Outro vendedor exige rotas.editar"`
	Semana     string `json:"semana,omitempty" jsonschema:"AAAA-MM-DD de qualquer dia da semana (padrão: hoje)"`
}

type ResultadoVisitaIn struct {
	ID              string `json:"id" jsonschema:"id (uuid) da visita feita (check-in já registrado)"`
	Resultado       string `json:"resultado" jsonschema:"pedido (vendeu) ou sem_pedido"`
	MotivoSemPedido string `json:"motivo_sem_pedido,omitempty" jsonschema:"obrigatório quando o resultado é sem_pedido; mais de um separe por vírgula"`
	Nota            string `json:"nota,omitempty" jsonschema:"o que aconteceu; aparece no Cliente 360 da próxima visita"`
	PedidoID        string `json:"pedido_id,omitempty" jsonschema:"id (uuid) do pedido feito na visita"`
	ProximaVisita   string `json:"proxima_visita,omitempty" jsonschema:"AAAA-MM-DD"`
	Quando          string `json:"quando,omitempty" jsonschema:"hora do check-out (RFC 3339; padrão: agora)"`
}

type PositivacaoIn struct {
	De            string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: 30 dias atrás)"`
	Ate           string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	VendedorID    string `json:"vendedor_id,omitempty" jsonschema:"vazio: todos (rotas.ver) ou a própria carteira"`
	SemCompraDias int    `json:"sem_compra_dias,omitempty" jsonschema:"limite de dias sem compra (padrão 45)"`
	SemVisitaDias int    `json:"sem_visita_dias,omitempty" jsonschema:"limite de dias sem visita (padrão 30)"`
}

type Cliente360In struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
}

type LinhaTempoClienteIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	Tipos     string `json:"tipos,omitempty" jsonschema:"vírgula: vendas, fiscal, financeiro, visitas, oportunidades, execucao, agenda, mensagens, notas (padrão: todos os que você pode ver)"`
	De        string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate       string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, inclusive"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"proximo_cursor da página anterior"`
	Limite    int    `json:"limite,omitempty" jsonschema:"itens por página (padrão 30, máximo 100)"`
}

type SugestaoPedidoIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	Origem    string `json:"origem,omitempty" jsonschema:"costuma_levar, faltou ou parecidos (padrão: todas)"`
}

type MetasRankingIn struct {
	Mes string `json:"mes,omitempty" jsonschema:"AAAA-MM (padrão: o mês atual)"`
}

type PainelSupervisorIn struct {
	Data string `json:"data,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
}

type MetasVendedorIn struct {
	VendedorID string `json:"vendedor_id" jsonschema:"id (uuid) do vendedor (funcionário)"`
	Mes        string `json:"mes,omitempty" jsonschema:"AAAA-MM (padrão: o mês atual)"`
}

type DefinirMetasVendedorIn struct {
	VendedorID     string `json:"vendedor_id" jsonschema:"id (uuid) do vendedor (funcionário)"`
	Mes            string `json:"mes" jsonschema:"AAAA-MM"`
	Valor          string `json:"valor,omitempty" jsonschema:"meta de vendas em reais (omitido = mantém a meta de valor; zero remove)"`
	LimparValor    bool   `json:"limpar_valor,omitempty" jsonschema:"remove a meta de valor do vendedor no mês"`
	LojaID         string `json:"loja_id,omitempty" jsonschema:"loja da meta de valor (padrão: a loja atual)"`
	PositivacaoPct *int   `json:"positivacao_pct,omitempty" jsonschema:"% da carteira que precisa comprar no mês"`
	MixLinhas      *int   `json:"mix_linhas,omitempty" jsonschema:"grupos de produtos diferentes vendidos no mês"`
	ClientesNovos  *int   `json:"clientes_novos,omitempty" jsonschema:"clientes novos na carteira no mês"`
	BonusMix       string `json:"bonus_mix,omitempty" jsonschema:"valor em reais somado à comissão ao atingir o mix"`
	BonusMeta      string `json:"bonus_meta,omitempty" jsonschema:"valor em reais somado à comissão ao atingir valor e positivação"`
}

// CRM de campo, fase 3: oportunidades e execução no ponto de venda. Sem fotos (nem os bytes) e sem contato do cliente.
type ListarOportunidadesIn struct {
	VendedorID string   `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor"`
	ClienteID  string   `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente"`
	EtapaID    string   `json:"etapa_id,omitempty" jsonschema:"id (uuid) da etapa (veja listar_etapas_oportunidade)"`
	Situacao   string   `json:"situacao,omitempty" jsonschema:"abertas, fechadas (últimos 90 dias) ou todas (padrão)"`
	Q          string   `json:"q,omitempty" jsonschema:"parte do título ou do nome do cliente"`
	Campo      []string `json:"campo,omitempty" maxItems:"20" jsonschema:"filtro por campo personalizado filtrável, «id_do_campo:valor» (veja listar_campos_extras)"`
}

type ResumoOportunidadesIn struct {
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor (padrão: todos, ou o dono da chave sem rotas.ver)"`
}

type EtapasOportunidadeOut struct {
	Etapas []rotas.EtapaOport `json:"etapas"`
}

type CriarOportunidadeIn struct {
	Titulo        string         `json:"titulo" jsonschema:"nome do negócio, ex.: Implantar gôndola de café"`
	ClienteID     string         `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	VendedorID    string         `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor (padrão: o dono da chave; outro exige rotas.editar)"`
	EtapaID       string         `json:"etapa_id,omitempty" jsonschema:"etapa aberta (padrão: a primeira)"`
	Valor         string         `json:"valor,omitempty" jsonschema:"valor esperado em reais"`
	Probabilidade *int           `json:"probabilidade,omitempty" jsonschema:"chance de fechar em % (padrão: a da etapa)"`
	Previsao      string         `json:"previsao,omitempty" jsonschema:"AAAA-MM-DD, previsão do fechamento"`
	ProximaAcao   string         `json:"proxima_acao,omitempty" jsonschema:"o que fazer em seguida"`
	ProximaAcaoEm string         `json:"proxima_acao_em,omitempty" jsonschema:"AAAA-MM-DD"`
	Observacoes   string         `json:"observacoes,omitempty" jsonschema:"anotações sobre o negócio"`
	Checklist     []string       `json:"checklist,omitempty" maxItems:"20" jsonschema:"se a etapa de abertura for exigente: ids dos itens do checklist confirmados"`
	CamposExtras  map[string]any `json:"campos_extras,omitempty" jsonschema:"campos personalizados: id do campo → valor (veja listar_campos_extras). Texto, número, data AAAA-MM-DD, opção da lista ou true/false"`
}

type MoverOportunidadeIn struct {
	ID            string         `json:"id" jsonschema:"id (uuid) da oportunidade"`
	EtapaID       string         `json:"etapa_id" jsonschema:"id (uuid) da etapa de destino"`
	MotivoPerdaID string         `json:"motivo_perda_id,omitempty" jsonschema:"em etapa perdida: motivo da lista de Motivos de perda dos orçamentos (ou use perda_obs)"`
	PerdaObs      string         `json:"perda_obs,omitempty" jsonschema:"em etapa perdida: o motivo em texto livre"`
	RetomarEm     string         `json:"retomar_em,omitempty" jsonschema:"AAAA-MM-DD, quando voltar a procurar o cliente"`
	PedidoID      string         `json:"pedido_id,omitempty" jsonschema:"em etapa ganha: o orçamento ou a venda do cliente que nasceu da oportunidade"`
	CamposExtras  map[string]any `json:"campos_extras,omitempty" jsonschema:"campos personalizados que a etapa de destino exige e ainda estão vazios (id do campo → valor)"`
	Checklist     []string       `json:"checklist,omitempty" maxItems:"20" jsonschema:"ids dos itens do checklist da etapa de destino que foram confirmados (os ids vêm em listar_etapas_oportunidade, campo checklist)"`
}

type ListarExecucoesIn struct {
	ClienteID  string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor"`
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: 30 dias atrás)"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	ComRuptura bool   `json:"com_ruptura,omitempty" jsonschema:"apenas as concluídas com item ausente"`
}

type ResumoExecucaoIn struct {
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: 30 dias atrás)"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor"`
}

func addRotasFase3(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_etapas_oportunidade", Description: "As etapas do funil de oportunidades (proposta, negociação, ganho, perdido…), com a quantidade e o valor de cada uma.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (EtapasOportunidadeOut, error) {
			e, err := d.Rotas.EtapasOport(ctx)
			return EtapasOportunidadeOut{Etapas: e}, err
		})
	def(b, &mcp.Tool{Name: "listar_oportunidades", Description: "Oportunidades (negócios maiores em negociação, separados dos pedidos) por etapa, vendedor, cliente ou situação, com valor, previsão, próxima ação e motivo da perda. O vendedor (rotas.visitar) vê apenas as dele; rotas.ver vê todas.", Annotations: ro},
		func(ctx context.Context, in ListarOportunidadesIn) (rotas.PaginaOportunidades, error) {
			return d.Rotas.ListarOportunidades(ctx, rotas.FiltroOportunidades{VendedorID: in.VendedorID, ClienteID: in.ClienteID, EtapaID: in.EtapaID, Situacao: in.Situacao, Q: in.Q, Campo: in.Campo, Page: 1, PerPage: 200})
		})
	def(b, &mcp.Tool{Name: "resumo_oportunidades", Description: "Os números do funil: valor em aberto e ponderado, ganho no mês, taxa de ganho dos últimos 90 dias e oportunidades com a próxima ação vencida.", Annotations: ro},
		func(ctx context.Context, in ResumoOportunidadesIn) (rotas.ResumoOportunidades, error) {
			return d.Rotas.ResumoOportunidades(ctx, in.VendedorID)
		})
	def(b, &mcp.Tool{Name: "criar_oportunidade", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Abre uma oportunidade (negócio em negociação) para um cliente da carteira. Não cria pedido: o pedido é criado pelo fluxo de orçamento e vinculado à oportunidade ganha. Exige rotas.visitar (a própria carteira) ou rotas.editar."},
		func(ctx context.Context, in CriarOportunidadeIn) (rotas.Oportunidade, error) {
			cli, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			vend, err := uidPonteiro(in.VendedorID, "vendedor_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			et, err := uidPonteiro(in.EtapaID, "etapa_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			e := rotas.OportunidadeInput{Titulo: in.Titulo, ClienteID: cli, VendedorID: vend, EtapaID: et, Valor: in.Valor, Probabilidade: in.Probabilidade, ProximaAcao: in.ProximaAcao, Observacoes: in.Observacoes, CamposExtras: in.CamposExtras, Checklist: in.Checklist}
			if in.Previsao != "" {
				e.Previsao = &in.Previsao
			}
			if in.ProximaAcaoEm != "" {
				e.ProximaAcaoEm = &in.ProximaAcaoEm
			}
			return d.Rotas.CriarOportunidade(ctx, e)
		})
	def(b, &mcp.Tool{Name: "mover_oportunidade", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Move a oportunidade de etapa. Para uma etapa perdida informe o motivo (motivo_perda_id da lista de Motivos de perda dos orçamentos) ou perda_obs; para uma etapa ganha, o pedido que nasceu dela (pedido_id) é opcional."},
		func(ctx context.Context, in MoverOportunidadeIn) (rotas.Oportunidade, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			et, err := uid(in.EtapaID, "etapa_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			mot, err := uidPonteiro(in.MotivoPerdaID, "motivo_perda_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			ped, err := uidPonteiro(in.PedidoID, "pedido_id")
			if err != nil {
				return rotas.Oportunidade{}, err
			}
			e := rotas.MoverOportunidadeInput{EtapaID: et, MotivoPerdaID: mot, PerdaObs: in.PerdaObs, PedidoID: ped, CamposExtras: in.CamposExtras, Checklist: in.Checklist}
			if in.RetomarEm != "" {
				e.RetomarEm = &in.RetomarEm
			}
			return d.Rotas.MoverOportunidade(ctx, id, e)
		})
	def(b, &mcp.Tool{Name: "listar_execucoes_pdv", Description: "Execuções no ponto de venda do cliente (checklist de presença e pesquisa rápida feitos na visita) por período, cliente ou vendedor, com a quantidade de itens ausentes (ruptura). Sem as fotos. O vendedor vê apenas as dele.", Annotations: ro},
		func(ctx context.Context, in ListarExecucoesIn) (rotas.PaginaExecucoes, error) {
			return d.Rotas.ListarExecucoes(ctx, rotas.FiltroExecucoes{ClienteID: in.ClienteID, VendedorID: in.VendedorID, De: in.De, Ate: in.Ate, ComRuptura: in.ComRuptura, Page: 1, PerPage: 200})
		})
	def(b, &mcp.Tool{Name: "resumo_execucao_pdv", Description: "O resumo da execução no ponto de venda no período: execuções feitas, rupturas por item (clientes com o item ausente), preço do concorrente (média, mínimo e máximo) e o placar por vendedor.", Annotations: ro},
		func(ctx context.Context, in ResumoExecucaoIn) (rotas.ResumoExecucao, error) {
			return d.Rotas.ResumoExecucao(ctx, in.De, in.Ate, in.VendedorID)
		})
}

func roteiroSemDadosPessoais(r rotas.RoteiroSemana) rotas.RoteiroSemana {
	for i := range r.Dias {
		for j := range r.Dias[i].Paradas {
			p := &r.Dias[i].Paradas[j]
			p.Lat, p.Lng, p.Endereco, p.Telefone = nil, nil, "", ""
		}
	}
	return r
}

func addRotas(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "ver_roteiro_semana", Description: "O roteiro de visitas da semana de um vendedor (padrão: o dono da chave, esta semana): visitas por dia, atrasadas em vermelho, frequência de cada cliente e duração das visitas feitas. Sem coordenadas, endereço nem telefone.", Annotations: ro},
		func(ctx context.Context, in RoteiroSemanaIn) (rotas.RoteiroSemana, error) {
			r, err := d.Rotas.Roteiro(ctx, rotas.FiltroRoteiro{VendedorID: in.VendedorID, Semana: in.Semana})
			return roteiroSemDadosPessoais(r), err
		})
	def(b, &mcp.Tool{Name: "ver_positivacao", Description: "Positivação e cobertura da carteira por vendedor no período: quantos clientes compraram, quantos foram visitados, sem visita e sem compra acima dos limites, e visitas curtas. Exige rotas.ver (ou a própria carteira com rotas.visitar).", Annotations: ro},
		func(ctx context.Context, in PositivacaoIn) (rotas.ResumoPositivacao, error) {
			return d.Rotas.Positivacao(ctx, rotas.FiltroPositivacao{De: in.De, Ate: in.Ate, VendedorID: in.VendedorID, SemCompraDias: orDefault(in.SemCompraDias, 45), SemVisitaDias: orDefault(in.SemVisitaDias, 30)})
		})
	def(b, &mcp.Tool{Name: "sugestao_pedido_cliente", Description: "Sugestão de pedido para um cliente: compras recorrentes (pelo ciclo de cada item), itens que o cliente comprava e que não constaram no último pedido e o que clientes semelhantes da região levam, com a quantidade ajustada ao saldo da loja atual. Apenas consulta; o pedido é montado no Modo vendedor. O vendedor (rotas.visitar) vê apenas a própria carteira; rotas.ver vê qualquer cliente.", Annotations: ro},
		func(ctx context.Context, in SugestaoPedidoIn) (rotas.SugestaoPedido, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return rotas.SugestaoPedido{}, err
			}
			return d.Rotas.SugestaoPedido(ctx, rotas.FiltroSugestao{ClienteID: id, Origem: in.Origem})
		})
	def(b, &mcp.Tool{Name: "ver_metas_ranking", Description: "Metas do mês (vendas, positivação, mix de linhas e clientes novos), ritmo esperado, comissão prevista e o ranking da equipe. O vendedor (rotas.visitar) vê os próprios números e a comissão prevista; dos colegas, apenas a posição e o percentual. Quem tem rotas.ver vê a posição e o percentual de todos; os valores e as metas dos outros vendedores exigem vendas.metas.editar ou vendas.comissoes.todos (e a comissão de todos, «ver comissões de todos»).", Annotations: ro},
		func(ctx context.Context, in MetasRankingIn) (rotas.MetasRanking, error) {
			return d.Rotas.MetasRanking(ctx, rotas.FiltroMetasRanking{Mes: in.Mes})
		}, emModulo(acesso.IAVendas))
	def(b, &mcp.Tool{Name: "painel_supervisor", Description: "O dia do supervisor: visitas feitas e planejadas por vendedor, vendedores em visita, pedidos do dia, alertas (visita contestada, curta ou sem check-out), positivação e o ranking de metas. Não traz coordenadas nem o trajeto: o mapa está disponível apenas na tela. Exige rotas.ver.", Annotations: ro},
		func(ctx context.Context, in PainelSupervisorIn) (rotas.PainelSupervisor, error) {
			p, err := d.Rotas.PainelSupervisor(ctx, rotas.FiltroPainel{Data: in.Data})
			pts := make([]rotas.PontoPainel, len(p.Pontos))
			for i, x := range p.Pontos {
				x.Lat, x.Lng = 0, 0
				pts[i] = x
			}
			p.Pontos = pts
			return p, err
		})
	def(b, &mcp.Tool{Name: "ver_metas_vendedor", Description: "As metas de um vendedor no mês (valor de vendas, loja da meta, positivação, mix de linhas, clientes novos e bônus) e a sugestão pela média dos meses fechados anteriores. É o que definir_metas_vendedor altera. Exige rotas.ver, rotas.editar ou vendas.metas.editar. Os valores (meta de valor, bônus e sugestão) de OUTRO vendedor só são retornados com vendas.metas.editar ou vendas.comissoes.todos; sem elas, bonus_mix e bonus_meta são retornados vazios e valor e sugestão, sem dados.", Annotations: ro},
		func(ctx context.Context, in MetasVendedorIn) (rotas.MetasVendedor, error) {
			id, err := uid(in.VendedorID, "vendedor_id")
			if err != nil {
				return rotas.MetasVendedor{}, err
			}
			return d.Rotas.MetasDoVendedor(ctx, id, in.Mes)
		}, emModulo(acesso.IAVendas))
	def(b, &mcp.Tool{Name: "definir_metas_vendedor", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true), IdempotentHint: true}, Description: "Define as metas de um vendedor no mês: valor de vendas (a mesma meta de Vendas › Metas), positivação (% da carteira), mix de linhas, clientes novos e os bônus da comissão. Valor omitido mantém a meta de valor; para removê-la use limpar_valor ou valor zero. Positivação, mix, clientes novos e bônus omitidos são removidos. Exige vendas.metas.editar; o agente apenas solicita e as metas são alteradas quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada."},
		func(ctx context.Context, in DefinirMetasVendedorIn) (rotas.MetasVendedor, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return rotas.MetasVendedor{}, err
			}
			id, err := uid(in.VendedorID, "vendedor_id")
			if err != nil {
				return rotas.MetasVendedor{}, err
			}
			e := rotas.MetasVendedorInput{Mes: in.Mes, Valor: in.Valor, LimparValor: in.LimparValor, PositivacaoPct: in.PositivacaoPct, MixLinhas: in.MixLinhas, ClientesNovos: in.ClientesNovos, BonusMix: in.BonusMix, BonusMeta: in.BonusMeta}
			if in.LojaID != "" {
				l, err := uid(in.LojaID, "loja_id")
				if err != nil {
					return rotas.MetasVendedor{}, err
				}
				e.LojaID = &l
			}
			return d.Rotas.DefinirMetasVendedor(ctx, id, e)
		}, emModulo(acesso.IAVendas))
	def(b, &mcp.Tool{Name: "ver_cliente_360", Description: "O cliente antes da visita: alertas (sem comprar além do ciclo, aniversário), títulos vencidos, crédito disponível, itens habituais não comprados nos últimos 90 dias, últimas compras e a nota da última visita. Sem contato (telefone, e-mail, WhatsApp).", Annotations: ro},
		func(ctx context.Context, in Cliente360In) (rotas.Cliente360, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return rotas.Cliente360{}, err
			}
			c, err := d.Rotas.Cliente360(ctx, id)
			c.Responsavel, c.Email, c.Telefone, c.WhatsAppURL = "", "", "", ""
			return c, err
		})
	def(b, &mcp.Tool{Name: "linha_do_tempo_cliente", Description: "A linha do tempo do cliente, do mais recente ao mais antigo: orçamentos e vendas, notas fiscais, títulos, visitas, oportunidades, execução no ponto de venda, agenda, mensagens e anotações. Cada tipo só é retornado se o grupo permitir a tela de origem (e, no CRM de campo, sem rotas.ver, apenas os registros do próprio vendedor). Sem telefone, e-mail, coordenadas nem texto de mensagens. Para a próxima página, envie o «proximo_cursor».", Annotations: ro},
		func(ctx context.Context, in LinhaTempoClienteIn) (rotas.PaginaLinhaTempo, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return rotas.PaginaLinhaTempo{}, err
			}
			p, err := d.Rotas.LinhaDoTempo(ctx, id, rotas.FiltroLinhaTempo{Tipos: in.Tipos, De: in.De, Ate: in.Ate, Cursor: in.Cursor, Limite: in.Limite})
			for i := range p.Itens {
				if p.Itens[i].Tipo == rotas.LTMensagens {
					p.Itens[i].Detalhe = "" // o texto das mensagens do cliente não vai a um provedor de IA
				}
			}
			return p, err
		})
	def(b, &mcp.Tool{Name: "gerar_roteiro_semana", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}, Description: "Gera as visitas da semana pela frequência de cada cliente (semanal, quinzenal, mensal) e rola as visitas atrasadas para hoje. Pode repetir sem duplicar. Para o dono da chave (rotas.visitar) ou, de outro vendedor, com rotas.editar."},
		func(ctx context.Context, in GerarRoteiroIn) (rotas.GerarRoteiroSaida, error) {
			e := rotas.GerarRoteiroInput{Semana: in.Semana}
			if in.VendedorID != "" {
				id, err := uid(in.VendedorID, "vendedor_id")
				if err != nil {
					return rotas.GerarRoteiroSaida{}, err
				}
				e.VendedorID = &id
			}
			r, err := d.Rotas.GerarRoteiro(ctx, e)
			r.Roteiro = roteiroSemDadosPessoais(r.Roteiro)
			return r, err
		})
	def(b, &mcp.Tool{Name: "registrar_resultado_visita", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Fecha uma visita do vendedor dono da chave (check-out): se vendeu ou não (com o motivo), a nota, o pedido e a próxima visita. A duração é calculada a partir do check-in; abaixo do mínimo da empresa, a visita é marcada como curta (apenas avisa). Apenas quem tem rotas.visitar e um cadastro de funcionário vinculado."},
		func(ctx context.Context, in ResultadoVisitaIn) (rotas.VisitaRegistro, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return rotas.VisitaRegistro{}, err
			}
			e := rotas.CheckoutInput{CheckoutEm: time.Now(), Resultado: in.Resultado, MotivoSemPedido: in.MotivoSemPedido, Nota: in.Nota}
			if in.Quando != "" {
				if e.CheckoutEm, err = time.Parse(time.RFC3339, in.Quando); err != nil {
					return rotas.VisitaRegistro{}, apperr.Invalid(map[string]string{"quando": "Use data e hora no formato RFC 3339."})
				}
			}
			if in.PedidoID != "" {
				p, err := uid(in.PedidoID, "pedido_id")
				if err != nil {
					return rotas.VisitaRegistro{}, err
				}
				e.PedidoID = &p
			}
			if in.ProximaVisita != "" {
				e.ProximaVisita = &in.ProximaVisita
			}
			v, err := d.Rotas.Checkout(ctx, id, e)
			return semDadosPessoais(v), err
		})
	def(b, &mcp.Tool{Name: "listar_rotas_visita", Description: "Lista as rotas de visita do período (padrão: hoje) na loja, com o cumprimento de cada uma (paradas, visitadas, contestadas, pedidos e valor). Exige rotas.ver.", Annotations: ro},
		func(ctx context.Context, in ListarRotasVisitaIn) (ItensComAvisoOut[rotas.RotaVisitaResumo], error) {
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]rotas.RotaVisitaResumo, error) {
				return d.Rotas.ListarRotas(ctx, rotas.FiltroRotas{LojaID: in.LojaID, De: in.De, Ate: in.Ate, VendedorID: in.VendedorID})
			})
			return ItensComAvisoOut[rotas.RotaVisitaResumo]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "ver_rota_visita", Description: "Mostra uma rota de visita: as paradas na ordem, clientes já visitados e as visitas do dia (com a distância e o motivo de cada contestação). Sem coordenadas, endereço nem telefone dos clientes. Exige rotas.ver.", Annotations: ro},
		func(ctx context.Context, in RotaIDIn) (RotaVisitaOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return RotaVisitaOut{}, err
			}
			r, aviso, err := comAviso(ctx, func(ctx context.Context) (rotas.RotaVisita, error) { return d.Rotas.ObterRota(ctx, id) })
			return RotaVisitaOut{RotaVisita: rotaSemDadosPessoais(r), AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "listar_visitas_contestadas", Description: "Lista as visitas contestadas (fora do raio do cliente, GPS impreciso, sem GPS ou ponto do cliente ainda não confirmado) que esperam decisão do gestor. Sem coordenadas. Exige rotas.ver.", Annotations: ro},
		func(ctx context.Context, in VisitasContestadasIn) (ItensComAvisoOut[rotas.VisitaRegistro], error) {
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]rotas.VisitaRegistro, error) {
				return d.Rotas.ListarVisitas(ctx, rotas.FiltroContestadas{LojaID: in.LojaID, De: in.De, Ate: in.Ate, VendedorID: in.VendedorID, Situacao: in.Situacao})
			})
			for i := range l {
				l[i] = semDadosPessoais(l[i])
			}
			return ItensComAvisoOut[rotas.VisitaRegistro]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "ver_minha_rota", Description: "A rota de visita do vendedor dono da chave (hoje, ou a partir de uma data), na loja atual. Apenas quem tem rotas.visitar e um cadastro de funcionário vinculado. Sem coordenadas, endereço nem telefone.", Annotations: ro},
		func(ctx context.Context, in MinhaRotaIn) (RotaCampoOut, error) {
			r, aviso, err := comAviso(ctx, func(ctx context.Context) (rotas.RotaCampo, error) { return d.Rotas.RotaDoCampo(ctx, in.Data, in.Dias) })
			for i := range r.Dias {
				ps := make([]rotas.ParadaRotaVisita, len(r.Dias[i].Paradas))
				for j, p := range r.Dias[i].Paradas {
					p.Lat, p.Lng, p.Endereco, p.Telefone = nil, nil, "", ""
					ps[j] = p
				}
				r.Dias[i].Paradas = ps
				for j := range r.Dias[i].Visitas {
					r.Dias[i].Visitas[j] = semDadosPessoais(r.Dias[i].Visitas[j])
				}
			}
			r.Clientes360 = []rotas.Cliente360{} // contato e financeiro do cliente não saem pelo MCP; use ver_cliente_360
			return RotaCampoOut{RotaCampo: r, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "sugerir_ordem_rota_visita", Description: "Sugere a melhor ordem para visitar uma lista de clientes (OSRM; se ele não responder, usa o mais próximo). Não salva nada. Exige rotas.editar.", Annotations: ro},
		func(ctx context.Context, in SugerirOrdemRotaIn) (rotas.OrdemSugerida, error) {
			ids, err := uuidsDe("cliente_ids", in.ClienteIDs)
			if err != nil {
				return rotas.OrdemSugerida{}, err
			}
			return d.Rotas.SugerirOrdem(ctx, rotas.SugerirOrdemInput{ClienteIDs: ids})
		})

	def(b, &mcp.Tool{Name: "montar_rota_visita", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Monta a rota de visita de um vendedor para um dia, com os clientes na ordem. Com repetir_semanas, repete nos próximos dias iguais da semana. Exige rotas.editar."},
		func(ctx context.Context, in MontarRotaIn) (rotas.RotaCriada, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			vend, err := uuid.Parse(in.VendedorID)
			if err != nil {
				return rotas.RotaCriada{}, apperr.Invalid(map[string]string{"vendedor_id": "Identificador inválido."})
			}
			ids, err := uuidsDe("cliente_ids", in.ClienteIDs)
			if err != nil {
				return rotas.RotaCriada{}, err
			}
			ps := make([]rotas.ParadaInput, len(ids))
			for i, id := range ids {
				ps[i].ClienteID = id
			}
			e := rotas.RotaVisitaInput{VendedorID: vend, Data: in.Data, Nome: in.Nome, Paradas: ps, RepetirSemanas: in.RepetirSemanas}
			if in.LojaID != "" {
				//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
				l, err := uuid.Parse(in.LojaID)
				if err != nil {
					return rotas.RotaCriada{}, apperr.Invalid(map[string]string{"loja_id": "Identificador inválido."})
				}
				e.LojaID = &l
			}
			r, err := d.Rotas.CriarRota(ctx, e)
			r.Rota = rotaSemDadosPessoais(r.Rota)
			return r, err
		})
	def(b, &mcp.Tool{Name: "julgar_visita_contestada", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Decide uma visita contestada: «aceitar» faz a visita valer; «manter» deixa contestada, mas vista pelo gestor. Exige rotas.editar."},
		func(ctx context.Context, in JulgarVisitaIn) (rotas.VisitaRegistro, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return rotas.VisitaRegistro{}, err
			}
			v, err := d.Rotas.JulgarVisita(ctx, id, rotas.JulgarInput{Decisao: in.Decisao, Observacao: in.Observacao})
			return semDadosPessoais(v), err
		})
	def(b, &mcp.Tool{Name: "registrar_visita", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Registra a visita do vendedor dono da chave a um cliente (o resultado: pedido ou sem pedido com o motivo). Coordenadas nunca passam pelo MCP: a visita registrada por esta ferramenta entra sempre como contestada («sem GPS») para o gestor decidir. Apenas quem tem rotas.visitar e um cadastro de funcionário vinculado."},
		func(ctx context.Context, in RegistrarVisitaIn) (rotas.VisitaRegistro, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			cli, err := uuid.Parse(in.ClienteID)
			if err != nil {
				return rotas.VisitaRegistro{}, apperr.Invalid(map[string]string{"cliente_id": "Identificador inválido."})
			}
			id := uuid.New()
			if in.ID != "" {
				if id, err = uidDeRegistroOpcional(in.ID, "id"); err != nil {
					return rotas.VisitaRegistro{}, err
				}
			}
			quando := time.Now()
			if in.Quando != "" {
				if quando, err = time.Parse(time.RFC3339, in.Quando); err != nil {
					return rotas.VisitaRegistro{}, apperr.Invalid(map[string]string{"quando": "Use data e hora no formato RFC 3339."})
				}
			}
			v, err := d.Rotas.RegistrarVisita(ctx, rotas.VisitaInput{ID: id, ClienteID: cli, CheckinEm: quando, Resultado: in.Resultado, MotivoSemPedido: in.MotivoSemPedido, Justificativa: in.Justificativa})
			return semDadosPessoais(v), err
		})

	def(b, &mcp.Tool{Name: "clientes_para_rota_visita", Description: "Lista os clientes ativos da carteira (de um vendedor ou de todos) para montar uma rota de visita, com cidade, bairro, última compra, dias sem comprar e se estão em risco, mais as cidades e os bairros para filtrar. Sem endereço, coordenadas nem telefone. Exige rotas.ver ou rotas.editar.", Annotations: ro},
		func(ctx context.Context, in ClientesParaRotaIn) (ClientesParaRotaOut, error) {
			r, err := d.Rotas.ClientesParaRota(ctx, rotas.FiltroClientesRota{VendedorID: in.VendedorID, Q: in.Q, Cidade: in.Cidade, Bairro: in.Bairro, SemCompraDias: in.SemCompraDias, EmRisco: in.EmRisco, Page: in.Pagina, PerPage: in.PorPagina})
			for i := range r.Items {
				r.Items[i].Endereco, r.Items[i].Lat, r.Items[i].Lng = "", nil, nil
			}
			return r, err
		})
	def(b, &mcp.Tool{Name: "ver_config_rotas_visita", Description: "Mostra a configuração das rotas de visita: o raio padrão do check-in (m), a precisão máxima do GPS (m), o checklist da visita e o mapa. Somente leitura: a alteração é feita pela tela. Exige rotas.visitar, rotas.ver ou rotas.editar.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (rotas.ConfigRotasVisita, error) {
			return d.Rotas.LerConfig(ctx)
		})
	def(b, &mcp.Tool{Name: "editar_rota_visita", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}, Description: "Altera o nome e a lista de clientes (na ordem) de uma rota de visita que não foi cancelada: clientes removidos da lista perdem a parada, mas as visitas já feitas permanecem no histórico. Envie a lista completa (consulte ver_rota_visita); km_previsto e min_previsto omitidos removem o previsto, como na tela. Sem coordenadas nem endereço na resposta. Requer escopo mcp:write; a chave só recebe a permissão rotas.editar se o criador a tiver."},
		func(ctx context.Context, in EditarRotaVisitaIn) (rotas.RotaVisita, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return rotas.RotaVisita{}, err
			}
			ps := make([]rotas.ParadaInput, len(in.Paradas))
			for i, p := range in.Paradas {
				if ps[i].ClienteID, err = uid(p.ClienteID, "paradas.cliente_id"); err != nil {
					return rotas.RotaVisita{}, err
				}
				ps[i].Minutos = p.Minutos
			}
			r, err := d.Rotas.EditarRota(ctx, id, rotas.RotaVisitaEdicao{Nome: in.Nome, Paradas: ps, KmPrevisto: in.KmPrevisto, MinPrevisto: in.MinPrevisto})
			return rotaSemDadosPessoais(r), err
		})
	def(b, &mcp.Tool{Name: "cancelar_rota_visita", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}, Description: "Cancela uma rota de visita: ela sai da agenda do vendedor e as prospecções encaminhadas a ela voltam para «Minhas». Não exclui nada: as visitas já feitas continuam no histórico e nas contestadas. Não há como reabrir a rota cancelada. Repetir é seguro. Requer escopo mcp:write; a chave só recebe a permissão rotas.editar se o criador a tiver."},
		func(ctx context.Context, in RotaIDIn) (CancelarRotaVisitaOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return CancelarRotaVisitaOut{}, err
			}
			if err := d.Rotas.CancelarRota(ctx, id); err != nil {
				return CancelarRotaVisitaOut{}, err
			}
			return CancelarRotaVisitaOut{Cancelada: true, ID: in.ID}, nil
		})
	if d.Vendas != nil {
		addCampo(b, d)
	}
}

// addCampo: o modo vendedor (campo), com as leituras das regras e da configuração e a conferência do pedido, que não grava.
func addCampo(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "ver_config_campo", Description: "Mostra se o catálogo do vendedor oculta o produto sem estoque (filtrar_estoque) e quais grupos de produtos aparecem mesmo sem estoque. Somente leitura: a alteração é feita pela tela. Exige vendas.orcamentos.ver, vendas.vendas.ver ou vendas.auxiliares.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (vendas.ConfigCampo, error) {
			return d.Vendas.ObterConfigCampo(ctx)
		})
	def(b, &mcp.Tool{Name: "regras_do_campo", Description: "Mostra os limites de venda do dono da chave (o funcionário): teto de desconto, pedido mínimo, preço bloqueado, máximo de parcelas e as formas de pagamento e tabelas de preço permitidas (vazio: todas). Exige vendas.orcamentos.ver ou vendas.vendas.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (vendas.RegrasCampo, error) {
			return d.Vendas.RegrasCampo(ctx)
		})
	def(b, &mcp.Tool{Name: "conferir_pedido_campo", Description: "Verifica um pedido de campo (os mesmos campos de criar_orcamento) com as regras do servidor, sem salvar nada: devolve o total e o desconto, ou o erro de cada regra (desconto acima do teto, pedido mínimo, parcelas, preço bloqueado, prazo fora do boleto e do cartão de crédito). No pedido do vendedor (este conferir e criar_orcamento ou criar_venda com offline_id), só boleto e cartão de crédito aceitam prazo e parcelas; nas demais formas o vencimento é a data do pedido. Use antes de criar_orcamento. Exige vendas.orcamentos.criar: a chave precisa do mcp:write e o criador, dessa permissão.", Annotations: ro},
		func(ctx context.Context, in vendas.PedidoInput) (ConferirPedidoCampoOut, error) {
			return d.Vendas.ConferirCampo(ctx, in)
		}, emModulo(acesso.IAVendas))
	if d.Relatorios != nil {
		def(b, &mcp.Tool{Name: "listar_perfis_percentuais", Description: "Lista os perfis salvos de percentuais da Conta da venda do dono da chave (nome, percentuais e total), para usar em simular_conta_item (perfil_id). Somente leitura: perfis são criados e excluídos pela tela. Exige ver custos (relatorios.custos.ver), que atualmente nenhum escopo de chave de API ou OAuth inclui: sem ela a chamada é recusada, como em simular_conta_item.", Annotations: ro},
			func(ctx context.Context, _ struct{}) (PerfisPercentuaisOut, error) {
				l, err := d.Relatorios.ListarPerfis(ctx)
				return PerfisPercentuaisOut{Itens: l}, err
			}, emModulo(acesso.IAVendas))
	}
}

func orDefault(v, padrao int) int {
	if v <= 0 {
		return padrao
	}
	return v
}
