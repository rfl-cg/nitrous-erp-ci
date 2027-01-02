package rotas

import (
	"time"

	"github.com/google/uuid"
)

// CRM de campo, fase 3: oportunidades (funil de negócios por cliente) e execução no ponto de venda do cliente (checklist, fotos de
// gôndola e pesquisa rápida). Mesmas permissões das fases 1 e 2: rotas.visitar (o vendedor, só a própria carteira), rotas.ver (lê tudo)
// e rotas.editar (monta etapas e campanhas, mexe nas oportunidades de outro vendedor). Não é o PDV/Balcão extinto.

// ---- Oportunidades ----

// ItemExigencia é um item do checklist de uma etapa. O id é estável: a oportunidade guarda os ids confirmados, e renomear o texto não perde o histórico.
type ItemExigencia struct {
	ID    string `json:"id,omitempty" required:"false" doc:"Vazio ao criar o item; o servidor define"`
	Texto string `json:"texto" minLength:"1" maxLength:"80" jsonschema:"o que o vendedor confirma (até 80 caracteres)"`
}

type EtapaOport struct {
	ID             uuid.UUID       `json:"id"`
	Nome           string          `json:"nome"`
	Tipo           string          `json:"tipo" enum:"aberta,ganha,perdida" doc:"Apenas as etapas «aberta» podem ser criadas e excluídas; há sempre uma «ganha» e uma «perdida»"`
	Ordem          int             `json:"ordem"`
	Cor            string          `json:"cor" enum:"info,warning,success,danger,neutral,accent"`
	Probabilidade  int             `json:"probabilidade" doc:"Chance padrão de fechar, em %, para as oportunidades que não têm a sua"`
	Ativa          bool            `json:"ativa"`
	Quantidade     int             `json:"quantidade" doc:"Oportunidades na etapa (nas fechadas, apenas as dos últimos 90 dias)"`
	Valor          string          `json:"valor" doc:"Soma dos valores das oportunidades da etapa"`
	CamposExigidos []uuid.UUID     `json:"campos_exigidos" doc:"Campos extras da oportunidade (entidade «oportunidade») que precisam estar preenchidos para entrar na etapa"`
	Checklist      []ItemExigencia `json:"checklist" doc:"Itens que o vendedor confirma para entrar na etapa (cada um com id estável)"`
}

type EtapaOportInput struct {
	Nome           string          `json:"nome" minLength:"1" maxLength:"40"`
	Cor            string          `json:"cor,omitempty" required:"false" enum:"info,warning,success,danger,neutral,accent,"`
	Probabilidade  *int            `json:"probabilidade,omitempty" required:"false" minimum:"0" maximum:"100"`
	Ordem          *int            `json:"ordem,omitempty" required:"false" minimum:"0" maximum:"100" doc:"Posição entre as etapas abertas. Vazio: no fim"`
	Ativa          *bool           `json:"ativa,omitempty" required:"false"`
	CamposExigidos []uuid.UUID     `json:"campos_exigidos,omitempty" required:"false" maxItems:"100" doc:"Ids de campos extras da oportunidade exigidos para entrar na etapa. Ausente = não altera; [] = nenhum"`
	Checklist      []ItemExigencia `json:"checklist,omitempty" required:"false" maxItems:"20" doc:"Itens do checklist da etapa (texto até 80 caracteres; informe o id para manter o item, sem id nasce um novo). Ausente = não altera; [] = nenhum"`
}

type Oportunidade struct {
	ID             uuid.UUID      `json:"id"`
	Titulo         string         `json:"titulo"`
	ClienteID      uuid.UUID      `json:"cliente_id"`
	Cliente        string         `json:"cliente"`
	Cidade         string         `json:"cidade"`
	VendedorID     uuid.UUID      `json:"vendedor_id"`
	Vendedor       string         `json:"vendedor"`
	EtapaID        uuid.UUID      `json:"etapa_id"`
	Etapa          string         `json:"etapa"`
	EtapaTipo      string         `json:"etapa_tipo" enum:"aberta,ganha,perdida"`
	Valor          string         `json:"valor"`
	Probabilidade  int            `json:"probabilidade" doc:"A da oportunidade ou, sem ela, a da etapa"`
	Previsao       *string        `json:"previsao" doc:"Data prevista do fechamento"`
	ProximaAcao    string         `json:"proxima_acao"`
	ProximaAcaoEm  *string        `json:"proxima_acao_em"`
	ProximaVencida bool           `json:"proxima_vencida" doc:"Aberta, com a próxima ação (ou a previsão, sem ação) em dia que já passou"`
	Observacoes    string         `json:"observacoes"`
	MotivoPerdaID  *uuid.UUID     `json:"motivo_perda_id"`
	MotivoPerda    string         `json:"motivo_perda"`
	PerdaObs       string         `json:"perda_obs"`
	RetomarEm      *string        `json:"retomar_em"`
	PedidoID       *uuid.UUID     `json:"pedido_id"`
	PedidoNumero   *int64         `json:"pedido_numero" doc:"Número do orçamento ou da venda vinculado quando a oportunidade foi ganha"`
	GanhaEm        *time.Time     `json:"ganha_em"`
	PerdidaEm      *time.Time     `json:"perdida_em"`
	CriadaEm       time.Time      `json:"criada_em"`
	AtualizadaEm   time.Time      `json:"atualizada_em"`
	CamposExtras   map[string]any `json:"campos_extras" doc:"Valores dos campos personalizados (id do campo → valor); as definições vêm de /campos-extras (entidade oportunidade)"`
}

type OportunidadeInput struct {
	Titulo        string         `json:"titulo" minLength:"1" maxLength:"120"`
	ClienteID     uuid.UUID      `json:"cliente_id"`
	VendedorID    *uuid.UUID     `json:"vendedor_id,omitempty" required:"false" doc:"Vazio: o próprio vendedor (ou o da carteira do cliente, para o gestor). Outro vendedor exige rotas.editar"`
	EtapaID       *uuid.UUID     `json:"etapa_id,omitempty" required:"false" doc:"Etapa aberta. Vazio: a primeira"`
	Valor         string         `json:"valor,omitempty" required:"false" doc:"Valor esperado (decimal)"`
	Probabilidade *int           `json:"probabilidade,omitempty" required:"false" minimum:"0" maximum:"100" doc:"Vazio: a da etapa"`
	Previsao      *string        `json:"previsao,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"AAAA-MM-DD; vazio remove"`
	ProximaAcao   string         `json:"proxima_acao,omitempty" required:"false" maxLength:"160"`
	ProximaAcaoEm *string        `json:"proxima_acao_em,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"AAAA-MM-DD; vazio remove"`
	Observacoes   string         `json:"observacoes,omitempty" required:"false" maxLength:"1000"`
	CamposExtras  map[string]any `json:"campos_extras,omitempty" required:"false" doc:"Campos personalizados (id do campo → valor). Na edição, ausente = não altera. Em campo numérico, número JSON é usado como informado; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	Checklist     []string       `json:"checklist,omitempty" required:"false" maxItems:"20" doc:"Apenas ao abrir em etapa com exigências: ids dos itens do checklist da etapa que foram confirmados"`
	Versao        *time.Time     `json:"versao,omitempty" required:"false" doc:"Só na edição: o atualizada_em lido antes, para não sobrescrever a alteração de outro usuário (409). Sem o campo, sobrescreve"`
}

type MoverOportunidadeInput struct {
	EtapaID       uuid.UUID      `json:"etapa_id"`
	MotivoPerdaID *uuid.UUID     `json:"motivo_perda_id,omitempty" required:"false" doc:"Da lista «Motivos de perda» dos orçamentos. Em «perdida» é obrigatório o motivo ou a observação"`
	PerdaObs      string         `json:"perda_obs,omitempty" required:"false" maxLength:"500"`
	RetomarEm     *string        `json:"retomar_em,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$" doc:"Data para retomar o contato com o cliente (apenas em «perdida»)"`
	PedidoID      *uuid.UUID     `json:"pedido_id,omitempty" required:"false" doc:"Em «ganha»: o orçamento ou a venda deste cliente que nasceu da oportunidade"`
	CamposExtras  map[string]any `json:"campos_extras,omitempty" required:"false" doc:"Campos que a etapa de destino exige e ainda estão vazios: são salvos junto com a alteração. Em campo numérico, número JSON é usado como informado; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	Checklist     []string       `json:"checklist,omitempty" required:"false" maxItems:"20" doc:"Ids dos itens do checklist da etapa de destino que o vendedor confirmou (todos são exigidos)"`
}

type VincularPedidoInput struct {
	PedidoID uuid.UUID `json:"pedido_id" doc:"Orçamento ou venda do mesmo cliente"`
}

type FiltroOportunidades struct {
	VendedorID string   `query:"vendedor_id" doc:"Vazio: todas (gestor) ou as do próprio vendedor"`
	ClienteID  string   `query:"cliente_id"`
	EtapaID    string   `query:"etapa_id"`
	Situacao   string   `query:"situacao" enum:"abertas,fechadas,todas," doc:"Padrão: todas. As fechadas são as dos últimos 90 dias"`
	Q          string   `query:"q" doc:"Título ou cliente"`
	Campo      []string `query:"campo,explode" maxItems:"20" doc:"Filtro por campo personalizado filtrável: id_do_campo:valor (repita para vários)"`
	Page       int      `query:"page" default:"1" minimum:"1"`
	PerPage    int      `query:"per_page" default:"100" minimum:"1" maximum:"200"`
}

type PaginaOportunidades struct {
	Items   []Oportunidade `json:"items"`
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	PerPage int            `json:"per_page"`
}

type ResumoOportunidades struct {
	Etapas         []EtapaOport `json:"etapas"`
	EmAbertoQtd    int          `json:"em_aberto_qtd"`
	EmAberto       string       `json:"em_aberto" doc:"Soma dos valores das oportunidades abertas" sensivel:"credito"`
	Ponderado      string       `json:"ponderado" doc:"Soma de valor × probabilidade das abertas"`
	GanhoMesQtd    int          `json:"ganho_mes_qtd"`
	GanhoMes       string       `json:"ganho_mes"`
	Ganhas         int          `json:"ganhas" doc:"Ganhas nos últimos 90 dias"`
	Perdidas       int          `json:"perdidas" doc:"Perdidas nos últimos 90 dias"`
	TaxaGanhoPct   int          `json:"taxa_ganho_pct" doc:"ganhas ÷ (ganhas + perdidas) nos últimos 90 dias"`
	ProximaVencida int          `json:"proxima_vencida" doc:"Abertas com a próxima ação em atraso"`
}

type Oport360 struct {
	ID            uuid.UUID `json:"id"`
	Titulo        string    `json:"titulo"`
	Etapa         string    `json:"etapa"`
	Valor         string    `json:"valor"`
	Previsao      *string   `json:"previsao"`
	ProximaAcao   string    `json:"proxima_acao"`
	ProximaAcaoEm *string   `json:"proxima_acao_em"`
	Vencida       bool      `json:"vencida"`
}

// ---- Execução no ponto de venda do cliente ----

type ItemExec struct {
	ID          uuid.UUID `json:"id"`
	Tipo        string    `json:"tipo" enum:"presenca,preco,numero,escolha,sim_nao" doc:"presenca: presente ou ausente (ausente é ruptura); preco e numero: valor digitado; escolha: uma das opções; sim_nao"`
	Texto       string    `json:"texto"`
	Opcoes      []string  `json:"opcoes"`
	Obrigatorio bool      `json:"obrigatorio"`
	Ordem       int       `json:"ordem"`
}

type CampanhaExec struct {
	ID      uuid.UUID  `json:"id"`
	Nome    string     `json:"nome"`
	Ativa   bool       `json:"ativa"`
	Inicio  *string    `json:"inicio"`
	Fim     *string    `json:"fim"`
	Itens   []ItemExec `json:"itens"`
	Vigente bool       `json:"vigente" doc:"Ativa e dentro do período: é a exibida ao vendedor"`
}

type ItemExecInput struct {
	ID          *uuid.UUID `json:"id,omitempty" required:"false" doc:"Item existente (mantém as respostas já dadas); vazio cria"`
	Tipo        string     `json:"tipo" enum:"presenca,preco,numero,escolha,sim_nao" jsonschema:"o que se responde. Valores: presenca, preco, numero, escolha, sim_nao"`
	Texto       string     `json:"texto" minLength:"1" maxLength:"160" jsonschema:"o item do checklist ou a pergunta (até 160 caracteres)"`
	Opcoes      []string   `json:"opcoes,omitempty" required:"false" maxItems:"8" doc:"Apenas para «escolha»"`
	Obrigatorio bool       `json:"obrigatorio,omitempty" required:"false" jsonschema:"a execução só é concluída com este item respondido"`
}

type CampanhaExecInput struct {
	Nome   string          `json:"nome" minLength:"1" maxLength:"60"`
	Ativa  *bool           `json:"ativa,omitempty" required:"false" doc:"Vazio: ativa"`
	Inicio *string         `json:"inicio,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$"`
	Fim    *string         `json:"fim,omitempty" required:"false" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$"`
	Itens  []ItemExecInput `json:"itens" maxItems:"40" doc:"Na ordem da tela. Item removido da lista é desativado (ou excluído, se nunca foi respondido)"`
}

type RespostaExec struct {
	ItemID     uuid.UUID `json:"item_id"`
	Presenca   string    `json:"presenca,omitempty" required:"false" enum:"presente,ausente," doc:"Apenas para itens de presença"`
	ValorNum   *string   `json:"valor_num,omitempty" required:"false" doc:"Preço ou número (decimal)"`
	ValorTexto string    `json:"valor_texto,omitempty" required:"false" maxLength:"160" doc:"Opção escolhida, «sim» ou «nao»"`
}

type ExecucaoInput struct {
	ID          uuid.UUID      `json:"id" doc:"Gerado no aparelho: reenviar a mesma execução não duplica"`
	CampanhaID  uuid.UUID      `json:"campanha_id"`
	ClienteID   uuid.UUID      `json:"cliente_id"`
	VisitaID    *uuid.UUID     `json:"visita_id,omitempty" required:"false" doc:"A visita em andamento (opcional)"`
	Status      string         `json:"status" enum:"rascunho,concluida"`
	IniciadaEm  time.Time      `json:"iniciada_em"`
	ConcluidaEm *time.Time     `json:"concluida_em,omitempty" required:"false"`
	Nota        string         `json:"nota,omitempty" required:"false" maxLength:"500"`
	Respostas   []RespostaExec `json:"respostas" maxItems:"60"`
}

type FotoExecInput struct {
	Foto     string    `json:"foto" maxLength:"850000" doc:"Foto de produto ou gôndola (data URL JPEG, PNG ou WebP, até 600 KB). Nunca de pessoas"`
	Legenda  string    `json:"legenda,omitempty" required:"false" maxLength:"60"`
	TiradaEm time.Time `json:"tirada_em"`
}

type FotoExec struct {
	ID       uuid.UUID `json:"id"`
	Legenda  string    `json:"legenda"`
	TiradaEm time.Time `json:"tirada_em"`
}

type RespostaVista struct {
	ItemID     uuid.UUID `json:"item_id"`
	Texto      string    `json:"texto"`
	Tipo       string    `json:"tipo"`
	Presenca   string    `json:"presenca"`
	ValorNum   *string   `json:"valor_num"`
	ValorTexto string    `json:"valor_texto"`
}

type Execucao struct {
	ID          uuid.UUID       `json:"id"`
	CampanhaID  uuid.UUID       `json:"campanha_id"`
	Campanha    string          `json:"campanha"`
	ClienteID   uuid.UUID       `json:"cliente_id"`
	Cliente     string          `json:"cliente"`
	VendedorID  uuid.UUID       `json:"vendedor_id"`
	Vendedor    string          `json:"vendedor"`
	VisitaID    *uuid.UUID      `json:"visita_id"`
	Status      string          `json:"status" enum:"rascunho,concluida"`
	IniciadaEm  time.Time       `json:"iniciada_em"`
	ConcluidaEm *time.Time      `json:"concluida_em"`
	Nota        string          `json:"nota"`
	Ausentes    int             `json:"ausentes" doc:"Itens de presença ausentes (ruptura)"`
	Pendentes   int             `json:"pendentes" doc:"Itens de presença sem resposta"`
	FotosQtd    int             `json:"fotos_qtd"`
	Respostas   []RespostaVista `json:"respostas" doc:"Apenas no detalhe (não são retornadas na lista)"`
	Fotos       []FotoExec      `json:"fotos"`
}

type FiltroExecucoes struct {
	ClienteID  string `query:"cliente_id"`
	VendedorID string `query:"vendedor_id" doc:"O vendedor sem rotas.ver vê apenas as próprias"`
	De         string `query:"de" doc:"AAAA-MM-DD. Padrão: 30 dias atrás"`
	Ate        string `query:"ate" doc:"AAAA-MM-DD. Padrão: hoje"`
	ComRuptura bool   `query:"com_ruptura" doc:"Apenas as concluídas com item ausente"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type PaginaExecucoes struct {
	Items   []Execucao `json:"items"`
	Total   int        `json:"total"`
	Page    int        `json:"page"`
	PerPage int        `json:"per_page"`
}

type ItemRuptura struct {
	Texto    string `json:"texto"`
	Clientes int    `json:"clientes" doc:"Clientes com o item ausente na última execução do período"`
}

type PrecoConcorrente struct {
	Texto   string `json:"texto" doc:"A pergunta de preço da campanha"`
	Media   string `json:"media"`
	Min     string `json:"min"`
	Max     string `json:"max"`
	Coletas int    `json:"coletas"`
}

type ResumoExecucao struct {
	De          string             `json:"de"`
	Ate         string             `json:"ate"`
	Concluidas  int                `json:"concluidas"`
	Rascunhos   int                `json:"rascunhos"`
	ComRuptura  int                `json:"com_ruptura" doc:"Execuções concluídas com pelo menos um item ausente"`
	Fotos       int                `json:"fotos"`
	Rupturas    []ItemRuptura      `json:"rupturas"`
	Precos      []PrecoConcorrente `json:"precos"`
	PorVendedor []ExecVendedor     `json:"por_vendedor"`
}

type ExecVendedor struct {
	VendedorID uuid.UUID `json:"vendedor_id"`
	Nome       string    `json:"nome"`
	Concluidas int       `json:"concluidas"`
	ComRuptura int       `json:"com_ruptura"`
}

type UltimaExecucao360 struct {
	ID        uuid.UUID `json:"id"`
	Data      string    `json:"data"`
	Campanha  string    `json:"campanha"`
	Status    string    `json:"status"`
	Ausentes  int       `json:"ausentes"`
	Pendentes int       `json:"pendentes"`
	Fotos     int       `json:"fotos"`
}
