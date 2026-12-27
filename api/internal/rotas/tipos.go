package rotas

import (
	"time"

	"github.com/google/uuid"
)

// Permissões (o servidor impõe; a tela só reflete). Nascem desligadas: só o grupo Administração («*») as tem.
const (
	PermVisitar = "rotas.visitar" // faz a própria rota e o check-in (Modo vendedor)
	PermVer     = "rotas.ver"     // vê as rotas, o cumprimento e as visitas de todos
	PermEditar  = "rotas.editar"  // monta rotas, corrige pontos de clientes, julga visitas contestadas e define o raio
)

// IDNome é uma referência curta (vendedor, cliente).
type IDNome struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type ConfigRotasVisita struct {
	RaioPadraoM    int      `json:"raio_padrao_m" doc:"Raio, em metros, em que o check-in vale sem contestação. Cada cliente pode ter o seu"`
	PrecisaoMaxM   int      `json:"precisao_max_m" doc:"Acima desta precisão do GPS (em metros) a visita é marcada como contestada"`
	VisitaCurtaMin int      `json:"visita_curta_min" doc:"Visita com duração inferior a este valor (em minutos), entre o check-in e o check-out, é marcada como «curta» para o supervisor"`
	Checklist      []string `json:"checklist" doc:"O que o vendedor confere em cada visita"`
	TilesURL       string   `json:"tiles_url" doc:"Modelo do endereço dos blocos do mapa ({z}/{x}/{y}); padrão: OpenStreetMap"`
	PMTilesURL     string   `json:"pmtiles_url" doc:"Endereço do arquivo PMTiles do mapa vetorial; vazio: usar os blocos raster de tiles_url"`
	Atribuicao     string   `json:"atribuicao" doc:"Texto de crédito do mapa, obrigatório sobre ele"`
}

type ConfigRotasVisitaInput struct {
	RaioPadraoM    int      `json:"raio_padrao_m" minimum:"20" maximum:"5000"`
	PrecisaoMaxM   int      `json:"precisao_max_m" minimum:"10" maximum:"1000"`
	Checklist      []string `json:"checklist" maxItems:"8" doc:"Até 8 itens de até 80 caracteres"`
	VisitaCurtaMin *int     `json:"visita_curta_min,omitempty" required:"false" minimum:"1" maximum:"120" doc:"Padrão 5 minutos. Vazio mantém o valor atual"`
}

type AncoraCliente struct {
	ClienteID    uuid.UUID `json:"cliente_id"`
	Lat          float64   `json:"lat"`
	Lng          float64   `json:"lng"`
	Origem       string    `json:"origem" enum:"geocodificada,manual,checkin" doc:"geocodificada: do endereço (Nominatim); manual: marcada pelo gestor; checkin: do primeiro check-in perto da porta"`
	RaioM        *int      `json:"raio_m" doc:"Raio próprio do cliente; vazio: o padrão da empresa"`
	RaioEfetivoM int       `json:"raio_efetivo_m"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type AncoraInput struct {
	Lat   float64 `json:"lat" minimum:"-90" maximum:"90"`
	Lng   float64 `json:"lng" minimum:"-180" maximum:"180"`
	RaioM *int    `json:"raio_m,omitempty" required:"false" minimum:"20" maximum:"5000" doc:"Vazio: o raio padrão da empresa"`
}

type GeocodificarInput struct {
	ClienteIDs []uuid.UUID `json:"cliente_ids" minItems:"1" maxItems:"15" doc:"Clientes sem ponto (ou com o endereço alterado). O serviço gratuito exige no máximo 1 consulta por segundo: por isso o lote é pequeno"`
}

type ResultadoGeocodificacao struct {
	ClienteID uuid.UUID      `json:"cliente_id"`
	Situacao  string         `json:"situacao" enum:"ok,ja_tinha,nao_achou,sem_endereco,erro"`
	DoCache   bool           `json:"do_cache"`
	Ancora    *AncoraCliente `json:"ancora"`
}

type GeocodificarSaida struct {
	Resultados []ResultadoGeocodificacao `json:"resultados"`
}

// ---- Rotas ----

type ParadaInput struct {
	ClienteID uuid.UUID `json:"cliente_id"`
	Minutos   int       `json:"minutos,omitempty" required:"false" minimum:"5" maximum:"480" doc:"Tempo previsto na visita (padrão 30)"`
}

type RotaVisitaInput struct {
	LojaID         *uuid.UUID    `json:"loja_id,omitempty" required:"false" doc:"Padrão: a loja atual"`
	VendedorID     uuid.UUID     `json:"vendedor_id" doc:"Funcionário (vendedor) que fará a rota"`
	Data           string        `json:"data" pattern:"^\\d{4}-\\d{2}-\\d{2}$" doc:"AAAA-MM-DD"`
	Nome           string        `json:"nome,omitempty" required:"false" maxLength:"80"`
	Paradas        []ParadaInput `json:"paradas" minItems:"1" maxItems:"100" doc:"Na ordem da visita"`
	RepetirSemanas int           `json:"repetir_semanas,omitempty" required:"false" minimum:"0" maximum:"12" doc:"Cria a mesma rota nos próximos N dias iguais da semana (pula o dia em que o vendedor já tem rota)"`
	KmPrevisto     *float64      `json:"km_previsto,omitempty" required:"false" minimum:"0" maximum:"10000"`
	MinPrevisto    *int          `json:"min_previsto,omitempty" required:"false" minimum:"0" maximum:"20000"`
}

type RotaVisitaEdicao struct {
	Nome        string        `json:"nome,omitempty" required:"false" maxLength:"80"`
	Paradas     []ParadaInput `json:"paradas" minItems:"1" maxItems:"100" doc:"A lista inteira, na nova ordem. Clientes removidos da lista perdem a parada; as visitas já feitas são mantidas"`
	KmPrevisto  *float64      `json:"km_previsto,omitempty" required:"false" minimum:"0" maximum:"10000"`
	MinPrevisto *int          `json:"min_previsto,omitempty" required:"false" minimum:"0" maximum:"20000"`
}

type CumprimentoRota struct {
	Paradas     int    `json:"paradas"`
	Visitadas   int    `json:"visitadas" doc:"Paradas com visita registrada no dia (mesmo contestada)"`
	Contestadas int    `json:"contestadas" doc:"Visitas do dia contestadas e ainda sem decisão do gestor"`
	Pedidos     int    `json:"pedidos" doc:"Pedidos do vendedor nos clientes visitados, feitos no dia"`
	Valor       string `json:"valor"`
}

type RotaVisitaResumo struct {
	ID          uuid.UUID       `json:"id"`
	LojaID      uuid.UUID       `json:"loja_id"`
	Data        string          `json:"data"`
	Nome        string          `json:"nome"`
	Vendedor    IDNome          `json:"vendedor"`
	Repete      bool            `json:"repete" doc:"Faz parte de uma série semanal"`
	Cancelada   bool            `json:"cancelada"`
	Cumprimento CumprimentoRota `json:"cumprimento"`
}

type ParadaRotaVisita struct {
	ID           uuid.UUID  `json:"id"`
	ClienteID    uuid.UUID  `json:"cliente_id"`
	Nome         string     `json:"nome"`
	Endereco     string     `json:"endereco" sensivel:"contato"`
	Bairro       string     `json:"bairro"`
	Cidade       string     `json:"cidade"`
	Telefone     string     `json:"telefone" sensivel:"contato"`
	Ordem        int        `json:"ordem"`
	Minutos      int        `json:"minutos"`
	Lat          *float64   `json:"lat"`
	Lng          *float64   `json:"lng"`
	AncoraOrigem string     `json:"ancora_origem" enum:",geocodificada,manual,checkin" doc:"Vazio: cliente sem ponto no mapa"`
	RaioM        int        `json:"raio_m"`
	UltimaCompra *string    `json:"ultima_compra" doc:"Data da última venda ao cliente"`
	VisitaID     *uuid.UUID `json:"visita_id" doc:"A última visita do vendedor a este cliente no dia"`
	VisitaStatus string     `json:"visita_status" enum:",normal,contestada"`
	Resultado    string     `json:"resultado" enum:",pedido,sem_pedido,em_andamento,sem_checkout"`
	Pedidos      int        `json:"pedidos"`
	Valor        string     `json:"valor"`
	// CRM de campo (fase 1)
	Frequencia   string  `json:"frequencia" enum:",semanal,quinzenal,mensal" doc:"Frequência de visita do cliente"`
	DataOriginal *string `json:"data_original" doc:"Dia em que a visita estava marcada, quando ela rolou de um dia anterior"`
	Atrasada     bool    `json:"atrasada" doc:"Visita de um dia anterior que rolou para este e ainda não foi feita"`
	AtrasoDias   int     `json:"atraso_dias" doc:"Quantos dias a visita está atrasada em relação ao dia original"`
	Rolada       bool    `json:"rolada" doc:"Parada de um dia passado já transferida para outro dia (não conta como atrasada novamente)"`
	CheckinEm    *string `json:"checkin_em" doc:"Momento do check-in da visita deste dia (RFC 3339)"`
	DuracaoMin   *int    `json:"duracao_min"`
	Curta        bool    `json:"curta" doc:"Visita mais curta que o mínimo da empresa (marca para o supervisor)"`
	EmAndamento  bool    `json:"em_andamento" doc:"Fez check-in e ainda não fez o check-out"`
	// VU-30: o vendedor tocou em «Fazer pedido» no check-in e o pedido ainda não chegou
	AguardaPedido bool `json:"aguarda_pedido,omitempty" required:"false" doc:"Em andamento à espera do pedido (tocou em «Fazer pedido»): passa a «pedido» quando ele existir"`
	// CRM de campo (fase 3)
	AlertasCRM int `json:"alertas_crm" doc:"Alertas de oportunidade, execução e ruptura do cliente (o detalhe está no Cliente 360)"`
}

type ItemChecklist struct {
	Texto string `json:"texto" maxLength:"80"`
	Feito bool   `json:"feito"`
}

type VisitaRegistro struct {
	ID              uuid.UUID       `json:"id"`
	ClienteID       uuid.UUID       `json:"cliente_id"`
	ClienteNome     string          `json:"cliente_nome"`
	Vendedor        IDNome          `json:"vendedor"`
	LojaID          uuid.UUID       `json:"loja_id"`
	RotaID          *uuid.UUID      `json:"rota_id"`
	Dia             string          `json:"dia"`
	CheckinEm       time.Time       `json:"checkin_em"`
	Status          string          `json:"status" enum:"normal,contestada"`
	Motivo          string          `json:"motivo" enum:",fora_do_raio,gps_impreciso,sem_gps,sem_ancora,ancora_nova,ancora_corrigida"`
	DistanciaM      *int            `json:"distancia_m"`
	PrecisaoM       *float64        `json:"precisao_m"`
	RaioM           int             `json:"raio_m"`
	Lat             *float64        `json:"lat" doc:"O ponto do check-in; é excluído após 12 meses"`
	Lng             *float64        `json:"lng"`
	PontoApagado    bool            `json:"ponto_apagado" doc:"Passados 12 meses, a posição foi excluída; os demais dados da visita são mantidos"`
	Justificativa   string          `json:"justificativa"`
	Checklist       []ItemChecklist `json:"checklist"`
	Resultado       string          `json:"resultado" enum:"pedido,sem_pedido,em_andamento,sem_checkout" doc:"em_andamento: check-in feito e check-out pendente; sem_checkout: em andamento até o fim do dia"`
	MotivoSemPedido string          `json:"motivo_sem_pedido"`
	ProximaVisita   *string         `json:"proxima_visita"`
	CheckoutEm      *time.Time      `json:"checkout_em"`
	DuracaoMin      *int            `json:"duracao_min" doc:"Minutos entre o check-in e o check-out"`
	Curta           bool            `json:"curta" doc:"Abaixo do mínimo de minutos da empresa: marca para o supervisor, nunca bloqueia"`
	Nota            string          `json:"nota"`
	PedidoID        *uuid.UUID      `json:"pedido_id" doc:"O pedido da visita (o informado ou o do vendedor neste cliente no dia)"`
	TemFoto         bool            `json:"tem_foto"`
	AncoraPedida    bool            `json:"ancora_pedida" doc:"O vendedor pediu para marcar este ponto como o do cliente"`
	Revisao         string          `json:"revisao" enum:",aceita,mantida"`
	RevisaoObs      string          `json:"revisao_obs"`
	RevisadaEm      *time.Time      `json:"revisada_em"`
}

type RotaVisita struct {
	RotaVisitaResumo
	KmPrevisto  *float64           `json:"km_previsto"`
	MinPrevisto *int               `json:"min_previsto"`
	Paradas     []ParadaRotaVisita `json:"paradas"`
	Visitas     []VisitaRegistro   `json:"visitas" doc:"As visitas do vendedor neste dia e nesta loja, no horário em que ocorreram (inclui as fora da rota)"`
}

type RotaCriada struct {
	Rota      RotaVisita `json:"rota"`
	Repetidas []string   `json:"repetidas" doc:"Datas em que a série semanal criou a mesma rota"`
	Ignoradas []string   `json:"ignoradas" doc:"Datas puladas porque o vendedor já tinha rota"`
}

type FiltroRotas struct {
	LojaID     string `query:"loja_id" doc:"Padrão: a loja atual"`
	De         string `query:"de" doc:"AAAA-MM-DD. Padrão: hoje"`
	Ate        string `query:"ate" doc:"AAAA-MM-DD. Padrão: o mesmo dia de «de»"`
	VendedorID string `query:"vendedor_id"`
}

type SugerirOrdemInput struct {
	ClienteIDs []uuid.UUID `json:"cliente_ids" minItems:"2" maxItems:"100" doc:"Os clientes da rota. O primeiro continua sendo o primeiro (o ponto de partida)"`
}

type OrdemSugerida struct {
	ClienteIDs []uuid.UUID `json:"cliente_ids" doc:"Na ordem sugerida"`
	SemPonto   []uuid.UUID `json:"sem_ponto" doc:"Clientes sem ponto no mapa: ficam no final, na ordem recebida"`
	Km         float64     `json:"km"`
	KmAntes    float64     `json:"km_antes" doc:"Quanto a ordem recebida percorria (estimativa em linha reta)"`
	Minutos    int         `json:"minutos" doc:"Tempo de deslocamento, sem as visitas"`
	Provedor   string      `json:"provedor" enum:"osrm,proximidade" doc:"osrm: pelas ruas; proximidade: plano B, sempre o mais perto (quando o serviço de rotas não respondeu)"`
}

type FiltroClientesRota struct {
	VendedorID    string `query:"vendedor_id" doc:"A carteira deste vendedor. Vazio: todos os clientes"`
	Q             string `query:"q" doc:"Nome, razão social ou CPF/CNPJ"`
	Cidade        string `query:"cidade"`
	Bairro        string `query:"bairro"`
	SemCompraDias int    `query:"sem_compra_dias" minimum:"0" maximum:"3650" doc:"Apenas quem não compra há mais de N dias (ou nunca comprou)"`
	EmRisco       bool   `query:"em_risco" doc:"Apenas a carteira em risco (sem compra há mais de 60 dias)"`
	Page          int    `query:"page" default:"1" minimum:"1"`
	PerPage       int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type ClienteParaRota struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	Endereco      string    `json:"endereco" sensivel:"contato"`
	Bairro        string    `json:"bairro"`
	Cidade        string    `json:"cidade"`
	UltimaCompra  *string   `json:"ultima_compra"`
	DiasSemCompra *int      `json:"dias_sem_compra"`
	EmRisco       bool      `json:"em_risco"`
	AncoraOrigem  string    `json:"ancora_origem" enum:",geocodificada,manual,checkin"`
	Lat           *float64  `json:"lat"`
	Lng           *float64  `json:"lng"`
}

type PaginaClientesRota struct {
	Items   []ClienteParaRota `json:"items"`
	Total   int               `json:"total"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
	Bairros []string          `json:"bairros" doc:"Bairros da carteira filtrada, para o filtro"`
	Cidades []string          `json:"cidades"`
}

// ---- Campo ----

type ParadaCampo = ParadaRotaVisita

type ParadaProspeccao struct {
	ID       uuid.UUID `json:"id"`
	Nome     string    `json:"nome"`
	Visitada bool      `json:"visitada"`
}

type DiaCampo struct {
	Prospeccoes []ParadaProspeccao `json:"prospeccoes,omitempty"`
	Data        string             `json:"data"`
	RotaID      *uuid.UUID         `json:"rota_id" doc:"Vazio: o vendedor não tem rota neste dia"`
	Nome        string             `json:"nome"`
	Paradas     []ParadaRotaVisita `json:"paradas"`
	Visitas     []VisitaRegistro   `json:"visitas"`
}

type RotaCampo struct {
	LojaID      uuid.UUID         `json:"loja_id"`
	BaixadoEm   time.Time         `json:"baixado_em" doc:"Quando o servidor montou esta resposta (o aparelho armazena para uso sem conexão)"`
	Config      ConfigRotasVisita `json:"config"`
	Dias        []DiaCampo        `json:"dias"`
	Clientes360 []Cliente360      `json:"clientes_360" doc:"O Cliente 360 das paradas dos 2 primeiros dias, para abrir sem conexão"`
	Execucao    []CampanhaExec    `json:"execucao" doc:"As campanhas de execução no ponto de venda vigentes (checklist e pesquisa), para preencher sem conexão"`
}

type VisitaInput struct {
	ID              uuid.UUID       `json:"id" doc:"Gerado no aparelho: reenviar o mesmo check-in não duplica"`
	ClienteID       uuid.UUID       `json:"cliente_id"`
	RotaID          *uuid.UUID      `json:"rota_id,omitempty" required:"false" doc:"Vazio: o servidor procura a rota do dia que tem este cliente; sem rota, é visita fora da rota"`
	CheckinEm       time.Time       `json:"checkin_em" doc:"Hora do check-in no aparelho (vale mesmo que o envio demore: o aparelho estava sem conexão)"`
	Lat             *float64        `json:"lat,omitempty" required:"false" minimum:"-90" maximum:"90" doc:"Um único ponto, no momento do check-in. Sem permissão de GPS, é enviado vazio e a visita é marcada como contestada"`
	Lng             *float64        `json:"lng,omitempty" required:"false" minimum:"-180" maximum:"180"`
	PrecisaoM       *float64        `json:"precisao_m,omitempty" required:"false" minimum:"0" maximum:"100000"`
	Justificativa   string          `json:"justificativa,omitempty" required:"false" maxLength:"500"`
	Checklist       []ItemChecklist `json:"checklist,omitempty" required:"false" maxItems:"8"`
	Resultado       string          `json:"resultado" enum:"pedido,sem_pedido,em_andamento" doc:"pedido: o vendedor fará (ou fez) o pedido; sem_pedido: informe o motivo; em_andamento: apenas o check-in; o resultado é informado no check-out"`
	MotivoSemPedido string          `json:"motivo_sem_pedido,omitempty" required:"false" maxLength:"80"`
	AguardaPedido   bool            `json:"aguarda_pedido,omitempty" required:"false" doc:"«Fazer pedido» no check-in: com resultado em_andamento, a visita passa automaticamente a «pedido» quando o pedido do cliente existir (no mesmo dia, do mesmo vendedor); sem pedido, não conta como venda"`
	ProximaVisita   *string         `json:"proxima_visita,omitempty" required:"false" pattern:"^\\d{4}-\\d{2}-\\d{2}$"`
	DefinirAncora   bool            `json:"definir_ancora,omitempty" required:"false" doc:"«Estou no cliente: usar este ponto como o endereço do cliente»: usa este ponto como o do cliente (só se ele não tinha ponto ou era o do endereço, e com GPS preciso). A visita fica contestada até o gestor aceitar"`
	Foto            string          `json:"foto,omitempty" required:"false" maxLength:"600000" doc:"Foto da fachada (opcional): JPEG como data URL (data:image/jpeg;base64,...), até 400 KB"`
	CheckoutEm      *time.Time      `json:"checkout_em,omitempty" required:"false" doc:"Visita já concluída no aparelho: check-in e check-out no mesmo envio"`
	Nota            string          `json:"nota,omitempty" required:"false" maxLength:"500"`
	PedidoID        *uuid.UUID      `json:"pedido_id,omitempty" required:"false"`
}

type FiltroContestadas struct {
	LojaID     string `query:"loja_id"`
	De         string `query:"de" doc:"AAAA-MM-DD. Padrão: 30 dias atrás"`
	Ate        string `query:"ate" doc:"AAAA-MM-DD. Padrão: hoje"`
	VendedorID string `query:"vendedor_id"`
	Situacao   string `query:"situacao" enum:"pendentes,decididas,todas" default:"pendentes"`
}

type JulgarInput struct {
	Decisao    string `json:"decisao" enum:"aceitar,manter" doc:"aceitar: a visita vale; manter: continua contestada (registrada como vista pelo gestor)"`
	Observacao string `json:"observacao,omitempty" required:"false" maxLength:"500"`
}
