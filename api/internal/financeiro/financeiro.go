// Package financeiro implementa o módulo Financeiro: lançamentos a pagar e a receber (a mesma entidade, nos dois
// sentidos), com baixa total, parcial e em lote, parcelamento, rateio, contas fixas e transferência entre contas,
// mais a base (plano de contas, categorias da DRE, contas bancárias, situações, formas de pagamento, tabelas de
// rateio e configurações). HTTP e MCP usam este mesmo service.
package financeiro

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

type Service struct {
	db                *db.DB
	mail              mailer.Sender
	msg               *mensageria.Service // BOL-01: WhatsApp do «Enviar boleto» (nil = desligado)
	limiteEnvioBoleto int                 // boletos enviados por hora, por empresa

	arquivos storage.Storage
	bancos   *bancosAPI         // integração bancária por API (F-20)
	mp       *mpIntegracao      // Mercado Pago (MP-01)
	cartoes  *cartoesIntegracao // busca pela API das adquirentes (CON-01)

	extratosPessoa, extratosUser *limite.Limitador // teto de e-mails de extrato por cadastro e por usuário
	enviosLanc, enviosUser       *limite.Limitador // teto de e-mails de documento (Pix, recibo, fatura) por lançamento e por usuário

	reg    *ai.Registry // «Adicionar com IA» (FIN-02): provedores e teto de custo do Assistente
	ledger *iagasto.Ledger

	// Gerente confere o código que libera o excesso do teto de pagamentos do dia (PERM-12); nil = sem liberação presencial.
	Gerente consumo.Gerente
}

func NewService(d *db.DB) *Service {
	return &Service{db: d, enviosLanc: limite.NovoLimitador(EnviosPorLancamentoHora, time.Hour), enviosUser: limite.NovoLimitador(EnviosPorUsuarioHora, time.Hour),
		extratosPessoa: limite.NovoLimitador(ExtratosPorPessoaHora, time.Hour), extratosUser: limite.NovoLimitador(ExtratosPorUsuarioHora, time.Hour)}
}

const (
	Pagar   = "pagar"
	Receber = "receber"
)

// permLanc: financeiro.pagar.* ou financeiro.receber.*
func permLanc(tipo, acao string) string { return "financeiro." + tipo + "." + acao }

func nomeTipo(tipo string) string {
	if tipo == Pagar {
		return "conta a pagar"
	}
	return "conta a receber"
}

func tipoValido(tipo string) error {
	if tipo != Pagar && tipo != Receber {
		return apperr.Invalid(map[string]string{"tipo": "Use pagar ou receber."})
	}
	return nil
}

// movimentacao do plano de contas que combina com o tipo do lançamento
func movimentacao(tipo string) string {
	if tipo == Pagar {
		return "pagamento"
	}
	return "recebimento"
}

// podeVerAux: quem lança contas precisa enxergar planos, contas, formas e situações.
func podeVerAux(ctx context.Context) error {
	return perms.Require(ctx, "financeiro.pagar.ver|financeiro.receber.ver|financeiro.auxiliares.ver")
}

// Entidades que só o financeiro confere (DUP-67: as consultas moram no catálogo de platform/db).
var (
	pessoasFinanceiro   = db.RegistrarEntidade("financeiro.pessoas", "pessoas", "papel IN ('cliente','fornecedor','transportadora') AND deleted_at IS NULL")
	planosAnaliticos    = db.RegistrarEntidade("financeiro.planos", "plano_contas", "nivel = 3 AND ativo")
	contasMae           = db.RegistrarEntidade("financeiro.contas_mae", "plano_contas", "nivel = 2")
	situacoesFinanceiro = db.RegistrarEntidade("financeiro.situacoes", "situacoes_financeiro", "")
	categoriasDRE       = db.RegistrarEntidade("financeiro.categorias", "categorias_dre", "")
)

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds.
var entidades = db.Tipos{
	"pessoas": pessoasFinanceiro, "funcionarios": db.Funcionarios, "planos": planosAnaliticos, "contas_mae": contasMae,
	"centros": db.CentrosCusto, "formas": db.FormasPagamento, "contas": db.ContasBancarias, "situacoes": situacoesFinanceiro,
	"categorias": categoriasDRE, "lojas": db.Lojas, "grupos_acesso": db.GruposAcesso,
}

// confere verifica (com RLS ativo) se os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, db.MsgRegistroInexistente, ids...)
}

func jsonMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }

// jsonMapa serializa um mapa (campos extras); nil vira {}.
func jsonMapa(m map[string]any) []byte {
	if m == nil {
		return []byte("{}")
	}
	return jsonMarshal(m)
}
