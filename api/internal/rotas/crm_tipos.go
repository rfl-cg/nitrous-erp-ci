package rotas

import (
	"nitrous/api/internal/vendas"
	"time"

	"github.com/google/uuid"
)

// CRM de campo, fase 1 (rotina da visita): frequência, roteiro da semana, cliente 360, check-out e positivação.
// Reaproveita as rotas, as paradas e as visitas da LX-05; as permissões são as mesmas (rotas.visitar, rotas.ver, rotas.editar).

// ---- Frequência de visita ----

type FrequenciaInput struct {
	Frequencia string `json:"frequencia" enum:"semanal,quinzenal,mensal"`
	DiaSemana  *int   `json:"dia_semana,omitempty" required:"false" minimum:"1" maximum:"6" doc:"1 = segunda … 6 = sábado. Vazio: o roteiro escolhe o dia mais leve"`
}

type FrequenciaCliente struct {
	ClienteID    uuid.UUID `json:"cliente_id"`
	Nome         string    `json:"nome"`
	Bairro       string    `json:"bairro"`
	Cidade       string    `json:"cidade"`
	Vendedor     *IDNome   `json:"vendedor"`
	Frequencia   string    `json:"frequencia" enum:",semanal,quinzenal,mensal" doc:"Vazio: cliente fora do roteiro automático"`
	DiaSemana    *int      `json:"dia_semana"`
	Sugerida     string    `json:"sugerida" enum:"semanal,quinzenal,mensal" doc:"Pelo intervalo médio entre as compras dos últimos 180 dias"`
	UltimaCompra *string   `json:"ultima_compra"`
	UltimaVisita *string   `json:"ultima_visita"`
}

type FiltroFrequencias struct {
	VendedorID    string `query:"vendedor_id" doc:"A carteira deste vendedor. Vazio: todos"`
	Q             string `query:"q" doc:"Nome ou CPF/CNPJ"`
	SemFrequencia bool   `query:"sem_frequencia" doc:"Apenas os clientes ainda sem frequência"`
	Page          int    `query:"page" default:"1" minimum:"1"`
	PerPage       int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type PaginaFrequencias struct {
	Items   []FrequenciaCliente `json:"items"`
	Total   int                 `json:"total"`
	Page    int                 `json:"page"`
	PerPage int                 `json:"per_page"`
}

type AplicarSugestoesInput struct {
	VendedorID uuid.UUID `json:"vendedor_id" doc:"Aplica a frequência sugerida aos clientes da carteira que ainda não têm uma"`
}

type AplicarSugestoesSaida struct {
	Aplicadas int `json:"aplicadas"`
}

// ---- Roteiro da semana ----

// ParadaRoteiro é a parada do roteiro da semana: a da rota (com frequência, atraso, check-in e duração, que o ParadaRotaVisita já traz)
// mais o trecho desde a parada anterior e os dias sem compra. Não repita aqui campo do ParadaRotaVisita: o do tipo de fora esconde o de
// dentro no JSON e ficaria sempre vazio.
type ParadaRoteiro struct {
	ParadaRotaVisita
	DiasSemCompra *int    `json:"dias_sem_compra"`
	TrechoKm      float64 `json:"trecho_km" doc:"Distância da parada anterior (linha reta × 1,3). A primeira conta de zero"`
	TrechoMin     int     `json:"trecho_min"`
}

type DiaRoteiro struct {
	Data      string          `json:"data"`
	RotaID    *uuid.UUID      `json:"rota_id" doc:"Vazio: sem rota neste dia"`
	Origem    string          `json:"origem" enum:",manual,frequencia"`
	Total     int             `json:"total"`
	Feitas    int             `json:"feitas"`
	Atrasadas int             `json:"atrasadas"`
	Km        float64         `json:"km"`
	Minutos   int             `json:"minutos" doc:"Deslocamento mais o tempo previsto de cada visita"`
	Paradas   []ParadaRoteiro `json:"paradas"`
}

type RoteiroSemana struct {
	Vendedor IDNome       `json:"vendedor"`
	De       string       `json:"de" doc:"Segunda-feira da semana"`
	Ate      string       `json:"ate" doc:"Domingo da semana"`
	Hoje     string       `json:"hoje"`
	Dias     []DiaRoteiro `json:"dias" doc:"Segunda a sexta; sábado e domingo apenas se tiverem rota"`
}

type FiltroRoteiro struct {
	VendedorID string `query:"vendedor_id" doc:"Vazio: o vendedor da conta (rotas.visitar)"`
	Semana     string `query:"semana" doc:"AAAA-MM-DD de qualquer dia da semana. Padrão: hoje"`
}

type GerarRoteiroInput struct {
	VendedorID *uuid.UUID `json:"vendedor_id,omitempty" required:"false" doc:"Vazio: o vendedor da conta"`
	Semana     string     `json:"semana,omitempty" required:"false" pattern:"^\\d{4}-\\d{2}-\\d{2}$" doc:"Qualquer dia da semana. Padrão: hoje"`
}

type GerarRoteiroSaida struct {
	Roteiro   RoteiroSemana `json:"roteiro"`
	Incluidas int           `json:"incluidas" doc:"Visitas novas, geradas pela frequência"`
	Roladas   int           `json:"roladas" doc:"Visitas atrasadas que rolaram para hoje"`
}

type OrdemRotaInput struct {
	ClienteIDs []uuid.UUID `json:"cliente_ids" minItems:"1" maxItems:"100" doc:"Todos os clientes da rota, na nova ordem. As visitas já feitas continuam no começo"`
}

type AdicionarVisitaInput struct {
	VendedorID *uuid.UUID `json:"vendedor_id,omitempty" required:"false" doc:"Vazio: o vendedor da conta"`
	Data       string     `json:"data" pattern:"^\\d{4}-\\d{2}-\\d{2}$"`
	ClienteID  uuid.UUID  `json:"cliente_id"`
	Posicao    string     `json:"posicao,omitempty" required:"false" enum:"melhor,fim" doc:"melhor: onde a rota anda menos (padrão); fim: depois da última parada"`
}

type FiltroSugestoes struct {
	VendedorID string `query:"vendedor_id" doc:"Vazio: o vendedor da conta"`
	Data       string `query:"data" doc:"AAAA-MM-DD do dia que recebe a visita. Padrão: hoje"`
	Q          string `query:"q" doc:"Busca na carteira (nome ou CPF/CNPJ). Vazio: apenas os que vencem pela frequência"`
}

type SugestaoVisita struct {
	ClienteID     uuid.UUID `json:"cliente_id"`
	Nome          string    `json:"nome"`
	Bairro        string    `json:"bairro"`
	Frequencia    string    `json:"frequencia" enum:",semanal,quinzenal,mensal"`
	Motivo        string    `json:"motivo" doc:"Por que está na lista, em uma frase"`
	DiasSemCompra *int      `json:"dias_sem_compra"`
	UltimaVisita  *string   `json:"ultima_visita"`
	Vence         bool      `json:"vence" doc:"A frequência já venceu para o dia"`
}

// ---- Cliente 360 ----

type Alerta360 struct {
	Tipo  string `json:"tipo" enum:"sem_compra,aniversario,titulos_vencidos,credito_esgotado,oportunidade,execucao,ruptura"`
	Nivel string `json:"nivel" enum:"info,warn,danger"`
	Texto string `json:"texto"`
}

type Titulo360 struct {
	Descricao  string `json:"descricao"`
	Vencimento string `json:"vencimento"`
	Valor      string `json:"valor" doc:"Saldo em aberto"`
	DiasAtraso int    `json:"dias_atraso"`
}

type Credito360 struct {
	Limite     *string `json:"limite" doc:"Vazio: sem limite" sensivel:"credito"`
	EmUso      string  `json:"em_uso" sensivel:"credito"`
	Disponivel *string `json:"disponivel" sensivel:"credito"`
	UsoPct     *int    `json:"uso_pct" sensivel:"credito"`
	// PERM-17: «credito» aqui = os valores acima não vieram (nulo não quer dizer «sem limite»)
	CamposOcultos []string `json:"campos_ocultos,omitempty" required:"false"`
}

type ItemNaoLevou struct {
	ItemID     uuid.UUID  `json:"item_id"`
	Nome       string     `json:"nome"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	Unidade    string     `json:"unidade"`
	Vezes      int        `json:"vezes" doc:"Em quantos pedidos dos últimos 90 dias o cliente levou"`
	QtdMedia   string     `json:"qtd_media"`
	UltimaVez  string     `json:"ultima_vez"`
	PaiID      uuid.UUID  `json:"pai_id" doc:"Produto do catálogo (o próprio item quando não é variação)"`
	Quantidade string     `json:"quantidade" doc:"A média arredondada como na sugestão de pedido: valor adicionado pelo «Adicionar» do app do vendedor"`
	// como na linha a repetir: o kit sem estoque próprio não tem saldo a conferir
	KitSemEstoque bool `json:"kit_por_componentes" doc:"Kit sem estoque próprio: a venda baixa os componentes, e o saldo do kit não se confere"`
}

type Compra360 struct {
	PedidoID uuid.UUID `json:"pedido_id"`
	Numero   int64     `json:"numero"`
	Data     string    `json:"data"`
	Total    string    `json:"total"`
	Itens    int       `json:"itens"`
	// VU-21: o que dá para repetir desta compra; vazio para quem não cria pedido e para compra de loja que a pessoa não enxerga
	Linhas         []vendas.LinhaRepetir `json:"linhas" doc:"As linhas da compra, para repetir o pedido com os preços de hoje"`
	LinhasOmitidas string                `json:"linhas_omitidas" enum:",grande,rota" doc:"Por que as linhas não vieram: grande = linhas demais para repetir pelo celular; rota = não está entre os dados que a rota baixa; vazio: vieram (ou não há)"`
}

type UltimaVisita360 struct {
	VisitaID   uuid.UUID `json:"visita_id"`
	Data       string    `json:"data"`
	Vendedor   string    `json:"vendedor"`
	Resultado  string    `json:"resultado"`
	Motivo     string    `json:"motivo"`
	DuracaoMin *int      `json:"duracao_min"`
	Nota       string    `json:"nota"`
}

type Cliente360 struct {
	ClienteID       uuid.UUID          `json:"cliente_id"`
	Nome            string             `json:"nome"`
	Responsavel     string             `json:"responsavel"`
	Email           string             `json:"email" sensivel:"contato"`
	Telefone        string             `json:"telefone" sensivel:"contato"`
	WhatsAppURL     string             `json:"whatsapp_url" doc:"Vazio: sem celular cadastrado" sensivel:"contato"`
	Frequencia      string             `json:"frequencia" enum:",semanal,quinzenal,mensal"`
	UltimaCompra    *string            `json:"ultima_compra"`
	DiasSemCompra   *int               `json:"dias_sem_compra"`
	CicloMedioDias  *int               `json:"ciclo_medio_dias" doc:"Intervalo médio entre as compras dos últimos 180 dias (precisa de 3 compras)"`
	Alertas         []Alerta360        `json:"alertas"`
	TitulosVencidos []Titulo360        `json:"titulos_vencidos" doc:"Vazio também para quem não vê o crédito do cliente"`
	TotalVencido    string             `json:"total_vencido" doc:"Texto vazio: oculto para quem não vê o crédito do cliente"`
	Credito         Credito360         `json:"credito"`
	NaoLevou        []ItemNaoLevou     `json:"nao_levou" doc:"Compras recorrentes do cliente (itens presentes em 2 ou mais pedidos nos últimos 90 dias) e que não constam no último pedido"`
	UltimasCompras  []Compra360        `json:"ultimas_compras"`
	UltimaVisita    *UltimaVisita360   `json:"ultima_visita"`
	NotasFixas      string             `json:"notas_fixas"`
	Oportunidades   []Oport360         `json:"oportunidades" doc:"Oportunidades abertas do cliente (o vendedor comum vê apenas as dele)"`
	UltimaExecucao  *UltimaExecucao360 `json:"ultima_execucao" doc:"Última execução no ponto de venda nos últimos 60 dias"`
	GeradoEm        time.Time          `json:"gerado_em"`
}

// ---- Check-out ----

// MotivosSemPedido é a lista de motivos do check-out sem pedido, na ordem da tela (`MOTIVOS_SEM_PEDIDO` em
// apps/web/src/pages/campo/rota-local.ts; um teste confere que as duas são iguais). A Visita ditada (CRM-G08) só devolve motivos desta lista.
var MotivosSemPedido = []string{"Comprador ausente", "Estoque cheio", "Preço", "Loja fechada", "Já comprou com outro", "Outro"}

type CheckoutInput struct {
	CheckoutEm      time.Time  `json:"checkout_em" doc:"Hora do check-out no aparelho"`
	Resultado       string     `json:"resultado" enum:"pedido,sem_pedido" doc:"pedido: vendeu; sem_pedido: informe o motivo"`
	MotivoSemPedido string     `json:"motivo_sem_pedido,omitempty" required:"false" maxLength:"80" doc:"Um ou mais motivos, separados por vírgula"`
	Nota            string     `json:"nota,omitempty" required:"false" maxLength:"500" doc:"Aparece no Cliente 360 da próxima visita"`
	PedidoID        *uuid.UUID `json:"pedido_id,omitempty" required:"false" doc:"O pedido feito na visita. Vazio: o servidor procura o pedido do vendedor neste cliente no dia"`
	ProximaVisita   *string    `json:"proxima_visita,omitempty" required:"false" pattern:"^\\d{4}-\\d{2}-\\d{2}$"`
}

// ---- Positivação e cobertura ----

type FiltroPositivacao struct {
	De            string `query:"de" doc:"AAAA-MM-DD. Padrão: 30 dias atrás"`
	Ate           string `query:"ate" doc:"AAAA-MM-DD. Padrão: hoje"`
	VendedorID    string `query:"vendedor_id" doc:"Vazio: todos (rotas.ver); o vendedor sem rotas.ver vê apenas a própria carteira"`
	SemCompraDias int    `query:"sem_compra_dias" default:"45" minimum:"1" maximum:"3650"`
	SemVisitaDias int    `query:"sem_visita_dias" default:"30" minimum:"1" maximum:"3650"`
}

type PositivacaoVendedor struct {
	Vendedor       IDNome `json:"vendedor"`
	Carteira       int    `json:"carteira"`
	Positivados    int    `json:"positivados" doc:"Clientes da carteira com venda no período"`
	Visitados      int    `json:"visitados" doc:"Clientes da carteira com visita no período"`
	PositivadosPct int    `json:"positivados_pct"`
	VisitadosPct   int    `json:"visitados_pct"`
	SemVisita      int    `json:"sem_visita" doc:"Sem visita há mais dias que o limite"`
	SemCompra      int    `json:"sem_compra" doc:"Sem compra há mais dias que o limite"`
	VisitasCurtas  int    `json:"visitas_curtas" doc:"Visitas do período abaixo do mínimo da empresa"`
	SemCheckout    int    `json:"sem_checkout" doc:"Visitas do período que ficaram sem check-out até o dia acabar (não contam como visita)"`
}

type ClienteNaoCoberto struct {
	ClienteID     uuid.UUID `json:"cliente_id"`
	Nome          string    `json:"nome"`
	Vendedor      IDNome    `json:"vendedor"`
	Frequencia    string    `json:"frequencia" enum:",semanal,quinzenal,mensal"`
	DiasSemCompra *int      `json:"dias_sem_compra"`
	DiasSemVisita *int      `json:"dias_sem_visita"`
	UltimaCompra  *string   `json:"ultima_compra"`
	UltimaVisita  *string   `json:"ultima_visita"`
	Positivado    bool      `json:"positivado"`
	Visitado      bool      `json:"visitado"`
}

type FiltroNaoCobertos struct {
	FiltroPositivacao
	Situacao string `query:"situacao" enum:"nao_cobertos,sem_visita,sem_compra" default:"nao_cobertos" doc:"nao_cobertos: sem visita e sem compra no período; sem_visita/sem_compra: acima dos limites de dias"`
	Page     int    `query:"page" default:"1" minimum:"1"`
	PerPage  int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type ResumoPositivacao struct {
	De             string                `json:"de"`
	Ate            string                `json:"ate"`
	Equipe         PositivacaoVendedor   `json:"equipe" doc:"Soma da carteira dos vendedores listados"`
	Vendedores     []PositivacaoVendedor `json:"vendedores"`
	VisitaCurtaMin int                   `json:"visita_curta_min"`
}

type PaginaNaoCobertos struct {
	Items   []ClienteNaoCoberto `json:"items"`
	Total   int                 `json:"total"`
	Page    int                 `json:"page"`
	PerPage int                 `json:"per_page"`
}
