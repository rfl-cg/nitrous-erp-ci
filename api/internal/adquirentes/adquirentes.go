// Package adquirentes é o modelo genérico da conciliação de cartões (CON-01): o que toda adquirente (Stone, Cielo, Rede,
// PagSeguro, Getnet…) entrega em arquivo ou API, reduzido ao que o Nitrous concilia: a venda (NSU, bandeira, autorização),
// as parcelas (bruto, taxa, líquido, data prevista e de pagamento, antecipação), cancelamentos, chargebacks e os pagamentos
// (o depósito que cai no banco). Cada adquirente é um adaptador pequeno que implementa Adquirente: lê o arquivo dela e devolve
// este modelo. O casamento com as contas a receber e com o extrato do banco é feito uma vez só, no Financeiro.
package adquirentes

import (
	"bytes"
	"compress/gzip"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/rede"
)

// MaxBytes é o maior arquivo aceito (já descompactado): um dia de uma loja grande cabe com folga.
const MaxBytes = 64 << 20

// Modalidades.
const (
	Credito = "credito"
	Debito  = "debito"
	Voucher = "voucher"
	Pix     = "pix"
	Boleto  = "boleto"
	Outro   = "outro"
)

// Tipos de evento de uma venda.
const (
	EvCancelamento    = "cancelamento"
	EvChargeback      = "chargeback"
	EvChargebackReemb = "chargeback_reembolso"
)

// Arquivo é o conteúdo de um arquivo (ou resposta de API) de conciliação de um dia.
type Arquivo struct {
	Adquirente     string
	Codigo         string // código do estabelecimento na adquirente (StoneCode, afiliação…)
	Layout         string
	DataReferencia time.Time
	Transacoes     []Transacao
	Pagamentos     []Pagamento
	Liquidacoes    []Liquidacao
}

// Transacao é uma venda no cartão. A mesma venda aparece em arquivos de dias diferentes (captura, pagamento, cancelamento): quem
// grava junta as partes pela Chave.
type Transacao struct {
	Chave       string // NSU / identificador único da venda na adquirente
	RefExterna  string // código que o lojista mandou (pedido, número da venda…)
	Capturada   bool   // este registro traz os dados da captura (bandeira, valor, autorização)
	CapturadaEm time.Time
	Metodo      string
	Bandeira    string
	Autorizacao string
	Cartao      string // cartão truncado (últimos dígitos)
	NumParcelas int
	Bruto       decimal.Decimal
	Cancelado   decimal.Decimal
	Terminal    string
	Grupo       string // resumo de vendas (RV) a que a venda pertence, quando a adquirente paga por resumo e não por venda (Rede)
	Parcelas    []Parcela
	Eventos     []Evento
}

// Parcela é uma parcela da venda (a vista tem uma).
type Parcela struct {
	Numero          int
	Bruto           decimal.Decimal
	Liquido         decimal.Decimal
	TaxaMDR         decimal.Decimal // MDR (ou a taxa única, quando a adquirente soma MDR e antecipação)
	TaxaAntecipacao decimal.Decimal
	TaxaUnica       bool // TaxaMDR já inclui a antecipação: não dá para separar
	Previsao        time.Time
	PagoEm          time.Time // zero = ainda não liquidada
	OriginalEm      time.Time // data original de pagamento, quando antecipada
	Antecipada      bool
	PagamentoChave  string
}

// Taxa é o que a adquirente reteve nesta parcela.
func (p Parcela) Taxa() decimal.Decimal { return p.TaxaMDR.Add(p.TaxaAntecipacao) }

// Evento é um cancelamento, chargeback ou reembolso de chargeback.
type Evento struct {
	Tipo     string
	Chave    string // identificador estável do evento dentro da venda
	Parcela  int    // 0 = a venda inteira
	Valor    decimal.Decimal
	Data     time.Time
	Cobranca time.Time // quando a adquirente desconta do repasse
	Motivo   string
	Cobrado  decimal.Decimal // valor que a adquirente cobra do lojista por causa do evento (desconta do repasse)
}

// Pagamento é um depósito da adquirente na conta do lojista.
type Pagamento struct {
	Chave    string
	Data     time.Time
	Valor    decimal.Decimal
	Carteira string // arranjo (ex.: «Visa Crédito»)
	Banco    string
	Agencia  string
	Conta    string
}

// Liquidacao diz que a parcela de número Numero de todas as vendas do Grupo (resumo de vendas) foi paga na Data. É para a adquirente
// que informa o pagamento por resumo, em arquivo separado do das vendas (Rede, EEFI): quem grava aplica nas parcelas que já
// conhece (e só nas que ainda não foram pagas), ligando-as ao Pagamento de chave PagamentoChave.
type Liquidacao struct {
	Grupo          string
	Numero         int
	Data           time.Time
	PagamentoChave string
	Antecipada     bool
	Encargos       decimal.Decimal // custo da antecipação do resumo inteiro nesta parcela (todas as vendas do Grupo), a ratear entre elas (Getnet)
	BrutoRV        decimal.Decimal // valor bruto do resumo nesta parcela: a base do rateio dos Encargos quando as vendas chegam em arquivos diferentes
}

// Adquirente é o adaptador de uma adquirente: lê o arquivo de conciliação dela.
type Adquirente interface {
	ID() string
	Nome() string
	// Ler interpreta o arquivo (aceita gzip). Erros vão à tela, em português e sem dado sensível.
	Ler(nome string, conteudo []byte) (*Arquivo, error)
}

var (
	mu       sync.RWMutex
	registro = map[string]Adquirente{}
)

// Registrar liga um adaptador (chamado na inicialização do app; registrar de novo o mesmo id troca o adaptador, o que acontece
// quando o app sobe mais de uma vez no mesmo processo, nos testes).
func Registrar(a Adquirente) {
	mu.Lock()
	defer mu.Unlock()
	registro[a.ID()] = a
}

// Obter devolve o adaptador registrado.
func Obter(id string) (Adquirente, bool) {
	mu.RLock()
	defer mu.RUnlock()
	a, ok := registro[id]
	return a, ok
}

// IDs lista os adaptadores registrados, em ordem.
func IDs() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(registro))
	for k := range registro {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Descompactar devolve o conteúdo em claro: aceita gzip (as adquirentes entregam o arquivo compactado) e limita o tamanho.
func Descompactar(b []byte) ([]byte, error) {
	if len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, errors.New("arquivo compactado inválido")
		}
		defer zr.Close()
		out, err := rede.LerCorpo(zr, MaxBytes)
		if errors.Is(err, rede.ErrCorpoGrande) {
			return nil, errors.New("arquivo grande demais")
		}
		if err != nil {
			return nil, errors.New("arquivo compactado inválido")
		}
		return out, nil
	}
	if len(b) > MaxBytes {
		return nil, errors.New("arquivo grande demais")
	}
	return b, nil
}
