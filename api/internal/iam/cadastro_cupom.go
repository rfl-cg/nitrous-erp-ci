package iam

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// Tipos de benefício de um cupom do Nitrous (os cupons das lojas são outra coisa: itens/cupons.go).
const (
	CupomPercentual    = "percentual"
	CupomValor         = "valor"
	CupomMesesGratis   = "meses_gratis"
	CupomPrecoMantido  = "preco_mantido"
	CupomTesteAmpliado = "teste_ampliado"
	CupomModulo        = "modulo_incluido"
	CupomLiberacao     = "liberacao"
)

// BeneficioCupom é o que um cupom concede. O valor zero (ID = uuid.Nil) quer dizer «cadastro sem cupom».
// Valores em texto decimal, como os preços do catálogo; datas em AAAA-MM-DD.
type BeneficioCupom struct {
	ID         uuid.UUID `json:"-"` // interno: o que o pedido de assinatura guarda; nunca sai na resposta pública
	Tipo       string    `json:"tipo" enum:"percentual,valor,meses_gratis,preco_mantido,teste_ampliado,modulo_incluido,liberacao"`
	Descricao  string    `json:"descricao" doc:"Texto pronto para a tela"`
	Percentual string    `json:"percentual,omitempty"`
	Valor      string    `json:"valor,omitempty" doc:"Desconto fixo em reais"`
	Meses      int       `json:"meses,omitempty"`
	Dias       int       `json:"dias,omitempty" doc:"Dias do teste ampliado"`
	Servico    string    `json:"servico,omitempty" doc:"Código do serviço incluído"`
	Ate        string    `json:"ate,omitempty" doc:"Último dia do benefício"`
	SemPrazo   bool      `json:"sem_prazo,omitempty"`
	Plano      string    `json:"plano,omitempty" doc:"Código do plano concedido pela liberação sem pagamento"`
	Desconto   string    `json:"desconto,omitempty" doc:"Desconto mensal em reais, sobre o preço do plano escolhido (texto decimal)"`
	NaCobranca bool      `json:"vale_na_cobranca,omitempty" doc:"Só passa a valer quando a cobrança começar"`
}

// Cupom é o que o cadastro de empresa nova precisa dos cupons. Quem implementa é o pacote cupons; sem ele vale SemCupom.
//
// Código vazio não é erro: devolve o benefício zero e não grava nada. plano e ciclo são os escolhidos no cadastro; cnpj vem só com
// dígitos (br.DocCNPJ) e pode ser vazio. Os erros são apperr.Invalid no campo «cupom» (ou «cnpj»).
type Cupom interface {
	// Conferir é a prévia pública: não reserva nem grava.
	Conferir(ctx context.Context, codigo, plano, ciclo, cnpj string) (BeneficioCupom, error)
	// Resgatar roda na transação do cadastro, já dentro da empresa nova (app.tenant_id definido): registra o uso e aplica o
	// benefício. Desfazer a transação libera o uso.
	Resgatar(ctx context.Context, tx pgx.Tx, codigo, plano, ciclo, cnpj string) (BeneficioCupom, error)
}

// CupomRecusado é a mesma resposta para todo código que não pode ser usado: não diz se ele existe, venceu ou esgotou.
const CupomRecusado = "Cupom inválido ou indisponível."

// SemCupom é o padrão: nenhum código é aceito.
type SemCupom struct{}

func (SemCupom) Conferir(_ context.Context, codigo, _, _, _ string) (BeneficioCupom, error) {
	return BeneficioCupom{}, recusaSemCupom(codigo)
}

func (SemCupom) Resgatar(_ context.Context, _ pgx.Tx, codigo, _, _, _ string) (BeneficioCupom, error) {
	return BeneficioCupom{}, recusaSemCupom(codigo)
}

func recusaSemCupom(codigo string) error {
	if codigo == "" {
		return nil
	}
	return apperr.Invalid(map[string]string{"cupom": CupomRecusado})
}

// ComCupom liga os cupons do Nitrous ao cadastro.
func (s *Service) ComCupom(c Cupom) { s.cupom = c }

// Cupons nunca devolve nil: sem ComCupom vale SemCupom.
func (s *Service) Cupons() Cupom {
	if s.cupom == nil {
		return SemCupom{}
	}
	return s.cupom
}
