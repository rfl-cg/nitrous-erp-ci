package mensalidades

import "time"

// Dinheiro vai como texto decimal («149.90») e datas de calendário como AAAA-MM-DD, como nas demais telas.

// Ciclos.
const (
	CicloMensal = "mensal"
	CicloAnual  = "anual"
)

// Tipos de fatura.
const (
	TipoMensalidade  = "mensalidade"
	TipoProporcional = "proporcional"
	TipoAvulsa       = "avulsa"
)

// Estados da fatura (plataforma_faturas.estado).
const (
	FaturaAEnviar    = "a_enviar"
	FaturaAberta     = "aberta"
	FaturaPaga       = "paga"
	FaturaVencida    = "vencida"
	FaturaCancelada  = "cancelada"
	FaturaEstornada  = "estornada"
	FaturaIsenta     = "isenta"
	FaturaContestada = "contestada"
)

// Estados da assinatura (plataforma_assinaturas.estado).
const (
	AssinaturaAguardando = "aguardando"
	AssinaturaAtiva      = "ativa"
	AssinaturaCancelada  = "cancelada"
)

// Motivos da somente consulta (planos.PlanoEmpresa.motivo_somente_leitura).
const (
	RestricaoAtraso       = "atraso"
	RestricaoCancelamento = "cancelamento"
)

// Situações de «Meu plano» (ContaAssinatura.situacao), na ordem em que o service decide.
const (
	SituacaoDesligada            = "desligada"      // cobrança desligada: a tela fica como antes
	SituacaoIsenta               = "isenta"         // R3
	SituacaoSemPreco             = "sem_preco"      // R4
	SituacaoSemTermos            = "sem_termos"     // R5
	SituacaoSemAssinatura        = "sem_assinatura" // pode contratar
	SituacaoAguardandoPagamento  = "aguardando_pagamento"
	SituacaoEmDia                = "em_dia"
	SituacaoEmAtraso             = "em_atraso"        // na carência, ainda grava
	SituacaoSomenteConsulta      = "somente_consulta" // restrita por atraso ou por cancelamento
	SituacaoCancelamentoAgendado = "cancelamento_agendado"
	SituacaoCancelada            = "cancelada"
)

// AdicionalAssinatura é um serviço além do plano, com o preço congelado por ciclo.
type AdicionalAssinatura struct {
	Servico string `json:"servico"`
	Nome    string `json:"nome"`
	Valor   string `json:"valor"`
}

// MudancaAssinatura é a redução ou troca de ciclo que vale na próxima renovação (R15). Também é o que fica em «mudanca» no banco.
type MudancaAssinatura struct {
	Ciclo      string                `json:"ciclo" enum:"mensal,anual"`
	Plano      string                `json:"plano"`
	PlanoNome  string                `json:"plano_nome"`
	Valor      string                `json:"valor"`
	Adicionais []AdicionalAssinatura `json:"adicionais"`
	ValeEm     string                `json:"vale_em" doc:"AAAA-MM-DD"`
}

// FaturaMensalidade é uma fatura da assinatura do Nitrous.
type FaturaMensalidade struct {
	ID           string     `json:"id" format:"uuid"`
	Tipo         string     `json:"tipo" enum:"mensalidade,proporcional,avulsa"`
	Competencia  string     `json:"competencia" doc:"AAAA-MM-DD, início do período cobrado"`
	PeriodoFim   string     `json:"periodo_fim,omitempty"`
	Descricao    string     `json:"descricao"`
	ValorCheio   string     `json:"valor_cheio"`
	Desconto     string     `json:"desconto"`
	Valor        string     `json:"valor"`
	Vencimento   string     `json:"vencimento"`
	Estado       string     `json:"estado" enum:"a_enviar,aberta,paga,vencida,cancelada,estornada,isenta,contestada"`
	Link         string     `json:"link,omitempty" doc:"Fatura hospedada do Asaas (https)"`
	LinkBoleto   string     `json:"link_boleto,omitempty"`
	Forma        string     `json:"forma,omitempty"`
	PagoEm       *time.Time `json:"pago_em,omitempty"`
	Estornado    string     `json:"estornado"`
	EstornoURL   string     `json:"estorno_url,omitempty" doc:"Boleto: onde o pagador informa a conta"`
	NotaID       string     `json:"nota_id,omitempty"`
	NotaSituacao string     `json:"nota_situacao,omitempty" enum:"pendente,rascunho,emitida,erro"`
}

// PlanoContratavel é um plano que a empresa pode escolher. Preço vazio: contratação indisponível naquele ciclo (R4).
type PlanoContratavel struct {
	Plano       string `json:"plano"`
	Nome        string `json:"nome"`
	PrecoMensal string `json:"preco_mensal,omitempty"`
	PrecoAnual  string `json:"preco_anual,omitempty"`
}

// ContaAssinatura é o que «Meu plano» e o MCP mostram. Com a cobrança desligada, só Ligada e Situacao vêm preenchidos.
type ContaAssinatura struct {
	Ligada            bool                  `json:"ligada"`
	Situacao          string                `json:"situacao" enum:"desligada,isenta,sem_preco,sem_termos,sem_assinatura,aguardando_pagamento,em_dia,em_atraso,somente_consulta,cancelamento_agendado,cancelada"`
	Ciclo             string                `json:"ciclo,omitempty" enum:"mensal,anual"`
	Plano             string                `json:"plano,omitempty"`
	PlanoNome         string                `json:"plano_nome,omitempty"`
	Valor             string                `json:"valor,omitempty" doc:"Valor do plano por ciclo, congelado"`
	Adicionais        []AdicionalAssinatura `json:"adicionais"`
	ValorTotal        string                `json:"valor_total,omitempty" doc:"Plano e adicionais, sem desconto"`
	ProximoVencimento string                `json:"proximo_vencimento,omitempty"`
	PagoAte           string                `json:"pago_ate,omitempty"`
	RestricaoEm       string                `json:"restricao_em,omitempty" doc:"Em atraso: dia em que o acesso passa a somente consulta"`
	CancelaEm         string                `json:"cancela_em,omitempty" doc:"Cancelamento: último dia de acesso completo"`
	Mudanca           *MudancaAssinatura    `json:"mudanca,omitempty"`
	FaturaAberta      *FaturaMensalidade    `json:"fatura_aberta,omitempty"`
	Planos            []PlanoContratavel    `json:"planos"`
	TermosVersao      int                   `json:"termos_versao,omitempty" doc:"Versão vigente dos termos, a aceitar para contratar"`
	TermosAceitos     bool                  `json:"termos_aceitos" doc:"Quem está consultando já aceitou a versão vigente"`
	ProvedorComFalha  bool                  `json:"provedor_com_falha" doc:"Há fatura ainda não enviada ao provedor"`
}

// PedidoAssinatura é o corpo de simular, contratar e alterar.
type PedidoAssinatura struct {
	Ciclo string `json:"ciclo" enum:"mensal,anual"`
	Plano string `json:"plano" minLength:"2" maxLength:"32"`
	// Adicionais: códigos dos adicionais a manter; ausente = todos os liberados hoje. Incluir um novo depende do dono do produto.
	Adicionais *[]string `json:"adicionais,omitempty" required:"false" maxItems:"40"`
	// TermosVersao: a versão aceita por quem contrata (R5).
	TermosVersao int `json:"termos_versao,omitempty" required:"false" minimum:"0"`
}

// SimulacaoAssinatura diz o que a escolha custa antes de confirmar (R14, R15).
type SimulacaoAssinatura struct {
	ValeAgora        bool     `json:"vale_agora" doc:"Falso: vale na próxima renovação"`
	ValorAgora       string   `json:"valor_agora" doc:"Fatura gerada ao confirmar (0.00: nenhuma)"`
	VencimentoAgora  string   `json:"vencimento_agora,omitempty"`
	ValorRenovacao   string   `json:"valor_renovacao"`
	RenovacaoEm      string   `json:"renovacao_em,omitempty"`
	DescontoAplicado string   `json:"desconto_aplicado" doc:"Cupom ou desconto na próxima fatura"`
	DeixaDeFuncionar []string `json:"deixa_de_funcionar" doc:"Serviços e limites perdidos; nada é excluído"`
}

// CancelamentoAssinatura é o pedido de cancelamento pela empresa (R18).
type CancelamentoAssinatura struct {
	Motivo string `json:"motivo" minLength:"3" maxLength:"500"`
}

// NovaFaturaAvulsa é a cobrança avulsa do console.
type NovaFaturaAvulsa struct {
	Empresa    string `json:"empresa" format:"uuid"`
	Valor      string `json:"valor" maxLength:"20"`
	Vencimento string `json:"vencimento" format:"date"`
	Descricao  string `json:"descricao" minLength:"3" maxLength:"200"`
}

// EntradaEstornoMensalidade: valor vazio é o total (R19).
type EntradaEstornoMensalidade struct {
	Valor string `json:"valor,omitempty" required:"false" maxLength:"20"`
}

// EstornoMensalidade é o resultado do pedido de estorno.
type EstornoMensalidade struct {
	Fatura    FaturaMensalidade `json:"fatura"`
	Concluido bool              `json:"concluido" doc:"Só com o status DONE no provedor"`
	Endereco  string            `json:"endereco,omitempty" doc:"Boleto: endereço para o pagador informar a conta"`
}

// DescontoAssinatura é o desconto dado pelo dono; percentual ou valor (os dois vazios retiram).
type DescontoAssinatura struct {
	Percentual string `json:"percentual,omitempty" required:"false" maxLength:"10"`
	Valor      string `json:"valor,omitempty" required:"false" maxLength:"20"`
	Ate        string `json:"ate,omitempty" required:"false" format:"date" doc:"Vazio: sem prazo"`
}

// ConferenciaCobranca é o resumo de uma conciliação (R24).
type ConferenciaCobranca struct {
	Conferidas  int `json:"conferidas"`
	Corrigidas  int `json:"corrigidas"`
	SemResposta int `json:"sem_resposta"`
}

// EstadoCobranca é a faixa de estado do console.
type EstadoCobranca struct {
	Modo            string     `json:"modo" enum:"desligada,sandbox,producao"`
	VariaveisFaltam []string   `json:"variaveis_faltam" doc:"Nomes das variáveis do servidor; nunca valores"`
	Simulada        bool       `json:"simulada" doc:"Asaas falso (desenvolvimento e testes)"`
	EventosComErro  int        `json:"eventos_com_erro"`
	Divergencias    int        `json:"divergencias"`
	UltimoAvisoEm   *time.Time `json:"ultimo_aviso_em,omitempty"`
}

// ReguaCobranca são os dias da régua (R9). RestringirDias nunca fica abaixo de 5.
type ReguaCobranca struct {
	AvisoAntesDias  int `json:"aviso_antes_dias" minimum:"1" maximum:"30"`
	AvisoDepoisDias int `json:"aviso_depois_dias" minimum:"1" maximum:"60"`
	RestringirDias  int `json:"restringir_dias" minimum:"5" maximum:"90"`
}

// ReguaPadrao é a da prévia aprovada.
func ReguaPadrao() ReguaCobranca {
	return ReguaCobranca{AvisoAntesDias: 3, AvisoDepoisDias: 5, RestringirDias: 15}
}

// ValorCompetencia é o preço de uma competência com o desconto vigente (cupom e desconto do dono): base da fatura e da receita recorrente.
type ValorCompetencia struct {
	Cheio    string
	Desconto string
	Valor    string
	CupomUso string // id do uso de cupom que deu o desconto; vazio = nenhum
}
