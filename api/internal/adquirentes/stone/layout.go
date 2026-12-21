package stone

import "encoding/xml"

// Estruturas do arquivo de conciliação da Stone (layouts 2.2, 2.4 e 2.5). Os nomes dos nós e dos campos são os da referência
// oficial: https://conciliacao.stone.com.br/reference/nossos-layouts (Header, FinancialTransactions, FinancialTransactionsAccounts,
// Payments, Trailer). Os tipos de cada campo (data aaaammdd, data e hora aaaammddHHmmss, decimal com ponto) estão nas páginas de
// cada nó, ex.: https://conciliacao.stone.com.br/reference/transaction-layout-2_5 e .../installments-layout2_5.
// Só entram aqui os campos que o Nitrous usa; o resto do arquivo (WalletPosition, FinancialEvents…) é ignorado.

type conciliacao struct {
	XMLName xml.Name `xml:"Conciliation"`
	Header  struct {
		GenerationDateTime string `xml:"GenerationDateTime"`
		StoneCode          string `xml:"StoneCode"` // layout 2.2 da API v1
		Document           string `xml:"Document"`
		PaymentProfileID   string `xml:"PaymentProfileId"`
		PoiType            string `xml:"PoiType"`
		LayoutVersion      string `xml:"LayoutVersion"`
		FileID             string `xml:"FileId"`
		ReferenceDate      string `xml:"ReferenceDate"`
	} `xml:"Header"`
	Transacoes []transacao `xml:"FinancialTransactions>Transaction"`
	Contas     []transacao `xml:"FinancialTransactionsAccounts>Transaction"`
	Pagamentos []pagamento `xml:"Payments>Payment"`
}

type transacao struct {
	Events struct {
		Captures            int `xml:"Captures"`
		Cancellations       int `xml:"Cancellations"`
		Cancellation        int `xml:"Cancellation"`
		Chargebacks         int `xml:"Chargebacks"`
		ChargebackRefunds   int `xml:"ChargebackRefunds"`
		Payments            int `xml:"Payments"`
		CancellationCharges int `xml:"CancellationCharges"`
	} `xml:"Events"`
	AcquirerTransactionKey  string `xml:"AcquirerTransactionKey"`
	InitiatorTransactionKey string `xml:"InitiatorTransactionKey"`
	ExternalOrderID         string `xml:"ExternalOrderId"`
	CaptureLocalDateTime    string `xml:"CaptureLocalDateTime"`
	AccountType             string `xml:"AccountType"`
	NumberOfInstallments    int    `xml:"NumberOfInstallments"`
	CapturedAmount          string `xml:"CapturedAmount"`
	CanceledAmount          string `xml:"CanceledAmount"`
	IssuerAuthorizationCode string `xml:"IssuerAuthorizationCode"`
	BrandID                 string `xml:"BrandId"`
	CardNumber              string `xml:"CardNumber"`
	PaymentMethod           string `xml:"PaymentMethod"`
	Poi                     struct {
		SerialNumber string `xml:"SerialNumber"`
		PoiType      string `xml:"PoiType"`
	} `xml:"Poi"`
	Cancelamentos []cancelamento `xml:"Cancellations>Cancellation"`
	Parcelas      []parcela      `xml:"Installments>Installment"`
	Chargebacks   []chargeback   `xml:"Chargebacks>Chargeback"`
	Reembolsos    []chargeback   `xml:"ChargebackRefunds>ChargebackRefund"`
}

type parcela struct {
	InstallmentNumber                     int    `xml:"InstallmentNumber"`
	GrossAmount                           string `xml:"GrossAmount"`
	NetAmount                             string `xml:"NetAmount"`
	PrevisionPaymentDate                  string `xml:"PrevisionPaymentDate"`
	PaymentDate                           string `xml:"PaymentDate"`
	SaleFee                               string `xml:"SaleFee"`
	MdrAmount                             string `xml:"MdrAmount"`
	AdvanceRateAmount                     string `xml:"AdvanceRateAmount"`
	OriginalPaymentDate                   string `xml:"OriginalPaymentDate"`
	AdvancedReceivableOriginalPaymentDate string `xml:"AdvancedReceivableOriginalPaymentDate"`
	PaymentKey                            string `xml:"PaymentKey"`
	PaymentID                             string `xml:"PaymentId"`
}

type cancelamento struct {
	PaymentID            string `xml:"PaymentId"`
	OperationKey         string `xml:"OperationKey"`
	InstallmentNumber    int    `xml:"InstallmentNumber"`
	CancellationDateTime string `xml:"CancellationDateTime"`
	ReturnedAmount       string `xml:"ReturnedAmount"`
	CancellationReason   string `xml:"CancellationReason"`
	Billing              struct {
		ChargedAmount       string `xml:"ChargedAmount"`
		PrevisionChargeDate string `xml:"PrevisionChargeDate"`
		ChargeDate          string `xml:"ChargeDate"`
	} `xml:"Billing"`
}

type chargeback struct {
	Cycle             int    `xml:"Cycle"`
	InstallmentNumber int    `xml:"InstallmentNumber"`
	Amount            string `xml:"Amount"`
	Date              string `xml:"Date"`
	ChargeDate        string `xml:"ChargeDate"`
	ReasonCode        string `xml:"ReasonCode"`
}

type pagamento struct {
	ID                 string `xml:"Id"`
	WalletTypeID       int    `xml:"WalletTypeId"`
	TotalAmount        string `xml:"TotalAmount"`
	FavoredBankAccount struct {
		Ispb              string `xml:"Ispb"`
		BankBranch        string `xml:"BankBranch"`
		BankAccountNumber string `xml:"BankAccountNumber"`
	} `xml:"FavoredBankAccount"`
}
