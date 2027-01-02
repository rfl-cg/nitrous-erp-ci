// Package cupons cuida dos cupons do Nitrous (assinatura da plataforma). Não tem relação com os cupons das lojas (itens/cupons.go).
//
// A avaliação, a trava, a contagem dos usos e a concessão do benefício ficam nas funções da migration 2760: a prévia pública, o cadastro
// de empresa nova e o console passam pela mesma. Nada é cobrado. O código de um cupom nunca vai para log nem para o Sentry.
package cupons

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/texto"
)

const (
	// cinco códigos errados por rede em 15 minutos fecham a prévia (além do teto de requisições do grupo «cupom»).
	errosPorIP     = 5
	janelaDosErros = 15 * time.Minute
)

// Mensagens das recusas. Inexistente, vencido, pausado, esgotado e plano errado são a mesma (iam.CupomRecusado).
const (
	msgCiclo         = "Este cupom vale somente para o ciclo mensal."
	msgCNPJObrigado  = "Informe o CNPJ para usar este cupom."
	msgCNPJUsado     = "Este CNPJ já utilizou este cupom."
	msgMuitosCodigos = "Muitos códigos incorretos. Aguarde 15 minutos e tente novamente."
)

// Service implementa iam.Cupom.
type Service struct {
	db    *db.DB
	Now   func() time.Time // relógio da validade (os testes o fixam)
	erros *limite.Limitador
}

var _ iam.Cupom = (*Service)(nil)

func NewService(d *db.DB) *Service {
	s := &Service{db: d, Now: time.Now, erros: limite.NovoLimitador(errosPorIP, janelaDosErros)}
	s.erros.Agora = func() time.Time { return s.Now() }
	s.erros.Teto = 20_000
	return s
}

// Normalizar é o código como ele é gravado: sem espaços e em maiúsculas. Só espaços = sem cupom.
func Normalizar(codigo string) string {
	return strings.ToUpper(strings.ReplaceAll(texto.Espacos(codigo), " ", ""))
}

// Conferir é a prévia: não reserva nem grava. Quem chama de uma rota pública passa pelo Previa, que limita os códigos errados.
func (s *Service) Conferir(ctx context.Context, codigo, plano, ciclo, cnpj string) (iam.BeneficioCupom, error) {
	codigo = Normalizar(codigo)
	if codigo == "" {
		return iam.BeneficioCupom{}, nil
	}
	var r resultado
	err := s.db.AppTx(ctx, func(tx pgx.Tx) (e error) {
		r, e = avaliacao(ctx, tx, `SELECT app_cupom_conferir($1,$2,$3,$4,$5)`, codigo, plano, ciclo, br.DocCNPJ(cnpj), s.Now())
		return e
	})
	if err != nil {
		return iam.BeneficioCupom{}, err
	}
	if !r.OK {
		// a prévia não diz que o CNPJ já usou: confirmaria que o código existe
		switch r.Motivo {
		case motivoCiclo:
			return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": msgCiclo})
		case motivoTesteMenor:
			return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": msgTesteMenor})
		}
		return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": iam.CupomRecusado})
	}
	return r.beneficio(), nil
}

// Resgatar roda na transação do cadastro, já dentro da empresa nova. Desfazer a transação libera o uso.
func (s *Service) Resgatar(ctx context.Context, tx pgx.Tx, codigo, plano, ciclo, cnpj string) (iam.BeneficioCupom, error) {
	codigo = Normalizar(codigo)
	if codigo == "" {
		return iam.BeneficioCupom{}, nil
	}
	// o cadastro responde ao código errado como a prévia: o mesmo limite por rede, ou a resposta dele serviria para descobrir códigos
	if ip := authctx.IP(ctx); ip != "" {
		return s.limitarErros(ip, func() (iam.BeneficioCupom, error) { return s.resgatar(ctx, tx, codigo, plano, ciclo, cnpj) })
	}
	return s.resgatar(ctx, tx, codigo, plano, ciclo, cnpj)
}

func (s *Service) resgatar(ctx context.Context, tx pgx.Tx, codigo, plano, ciclo, cnpj string) (iam.BeneficioCupom, error) {
	r, err := avaliacao(ctx, tx, `SELECT app_cupom_resgatar($1,$2,$3,$4,$5)`, codigo, plano, ciclo, br.DocCNPJ(cnpj), s.Now())
	if err != nil {
		return iam.BeneficioCupom{}, err
	}
	if !r.OK {
		switch r.Motivo {
		case motivoCiclo:
			return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": msgCiclo})
		case motivoCNPJObrigatorio:
			return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cnpj": msgCNPJObrigado})
		case motivoCNPJUsado:
			return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cnpj": msgCNPJUsado})
		case motivoTesteMenor:
			return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": msgTesteMenor})
		}
		return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": iam.CupomRecusado})
	}
	return r.beneficio(), nil
}

// Previa é a conferência pública: depois de cinco códigos errados da mesma rede, responde 429 mesmo para um código certo.
func (s *Service) Previa(ctx context.Context, ip, codigo, plano, ciclo, cnpj string) (iam.BeneficioCupom, error) {
	if Normalizar(codigo) == "" {
		return iam.BeneficioCupom{}, apperr.Invalid(map[string]string{"cupom": "Informe o código do cupom."})
	}
	return s.limitarErros(ip, func() (iam.BeneficioCupom, error) { return s.Conferir(ctx, codigo, plano, ciclo, cnpj) })
}

// limitarErros conta só os códigos recusados; com cinco na janela, nem o código certo é conferido.
func (s *Service) limitarErros(ip string, conferir func() (iam.BeneficioCupom, error)) (iam.BeneficioCupom, error) {
	chave := limite.ChaveIP(ip)
	// reserva antes de conferir (tentativas paralelas não furam o limite) e devolve quando não foi um código errado
	if espera, ok := s.erros.Permitir(chave); !ok {
		return iam.BeneficioCupom{}, apperr.TooManyRequests(msgMuitosCodigos, espera)
	}
	b, err := conferir()
	var recusa *apperr.Error
	if !errors.As(err, &recusa) || recusa.Fields["cupom"] != iam.CupomRecusado {
		s.erros.Devolver(chave)
	}
	return b, err
}

// ---------- resposta das funções do banco ----------

const (
	motivoCiclo           = "ciclo"
	motivoCNPJObrigatorio = "cnpj_obrigatorio"
	motivoCNPJUsado       = "cnpj_usado"
	motivoTesteMenor      = "teste_menor"
	msgTesteMenor         = "O período deste cupom não passa do período de teste atual."
)

// termos é o benefício como o banco o devolve e como fica guardado no uso.
type termos struct {
	ID          uuid.UUID `json:"id"`
	Tipo        string    `json:"tipo"`
	Percentual  string    `json:"percentual"`
	Valor       string    `json:"valor"`
	Meses       int       `json:"meses"`
	Dias        int       `json:"dias"`
	Servico     string    `json:"servico"`
	ServicoNome string    `json:"servico_nome"`
	Plano       string    `json:"plano"`
	PlanoNome   string    `json:"plano_nome"`
	Ate         string    `json:"ate"`
	SemPrazo    bool      `json:"sem_prazo"`
	Desconto    string    `json:"desconto"`
}

type resultado struct {
	OK     bool   `json:"ok"`
	Motivo string `json:"motivo"`
	termos
}

// avaliacao roda uma das funções da migration 2760 e lê o jsonb dela.
func avaliacao(ctx context.Context, tx pgx.Tx, sql string, args ...any) (r resultado, err error) {
	var cru []byte
	if err = tx.QueryRow(ctx, sql, args...).Scan(&cru); err != nil {
		return r, err
	}
	return r, json.Unmarshal(cru, &r)
}

// naCobranca: desconto, preço mantido e meses sem mensalidade só passam a valer quando a cobrança começar.
func naCobranca(tipo string) bool {
	switch tipo {
	case iam.CupomPercentual, iam.CupomValor, iam.CupomMesesGratis, iam.CupomPrecoMantido:
		return true
	}
	return false
}

func (t termos) beneficio() iam.BeneficioCupom {
	return iam.BeneficioCupom{ID: t.ID, Tipo: t.Tipo, Descricao: descrever(t), Percentual: t.Percentual, Valor: t.Valor, Meses: t.Meses, Dias: t.Dias,
		Servico: t.Servico, Ate: t.Ate, SemPrazo: t.SemPrazo, Plano: t.Plano, Desconto: t.Desconto, NaCobranca: naCobranca(t.Tipo)}
}
