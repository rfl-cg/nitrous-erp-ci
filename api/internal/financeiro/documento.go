package financeiro

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Modelos de impressão do lançamento (FIN-01).
const (
	DocRecibo = "recibo"
	DocFatura = "fatura"
)

type DocumentoBaixa struct {
	Data      string `json:"data"`
	Valor     string `json:"valor" doc:"Quanto do lançamento esta baixa quitou"`
	FormaNome string `json:"forma_nome"`
	ContaNome string `json:"conta_nome"`
	AtorNome  string `json:"ator_nome" doc:"Usuário que registrou a baixa no sistema"`
}

// DocumentoLancamento são os dados do recibo ou da fatura de um lançamento. A tela de impressão e o MCP leem daqui.
type DocumentoLancamento struct {
	Modelo         string                   `json:"modelo" enum:"recibo,fatura"`
	Tipo           string                   `json:"tipo" enum:"pagar,receber"`
	Numero         int64                    `json:"numero"`
	Descricao      string                   `json:"descricao"`
	Parcela        int                      `json:"parcela"`
	Parcelas       int                      `json:"parcelas"`
	Empresa        string                   `json:"empresa"`
	LojaNome       string                   `json:"loja_nome"`
	LojaCNPJ       string                   `json:"loja_cnpj"`
	Logo           string                   `json:"logo" doc:"Logomarca da loja (data URL); vazio se não houver"`
	ParteNome      string                   `json:"parte_nome" doc:"Cliente (a receber) ou fornecedor (a pagar); funcionário quando for o caso"`
	ParteDocumento string                   `json:"parte_documento" sensivel:"pessoal"`
	Vencimento     string                   `json:"vencimento"`
	Competencia    string                   `json:"competencia"`
	Status         string                   `json:"status" enum:"em_aberto,parcial,atrasado,confirmado,cancelado"`
	Valor          string                   `json:"valor" doc:"Total do lançamento: valor + juros - desconto"`
	ValorPago      string                   `json:"valor_pago"`
	Saldo          string                   `json:"saldo"`
	ValorRecibo    string                   `json:"valor_recibo" doc:"Recibo: o valor recebido ou pago (soma das baixas ativas); fatura: o total"`
	ValorExtenso   string                   `json:"valor_extenso" doc:"ValorRecibo por extenso, em reais"`
	Baixas         []DocumentoBaixa         `json:"baixas" doc:"Baixas ativas (as estornadas não entram)"`
	DataQuitacao   string                   `json:"data_quitacao" doc:"Data da última baixa ativa (recibo)"`
	ParcelasGrupo  []LancamentoParcelaGrupo `json:"parcelas_grupo" doc:"Fatura: todas as parcelas do mesmo parcelamento"`
	Observacao     string                   `json:"observacao"`
	TextoPadrao    string                   `json:"texto_padrao" doc:"Fatura: texto padrão das faturas (Configurações financeiras); vazio: sem texto"`
	EmitidoEm      string                   `json:"emitido_em" doc:"Data de hoje (Brasília), AAAA-MM-DD"`
}

// Documento monta os dados do recibo (lançamento quitado, a pagar ou a receber) ou da fatura (só a receber).
// Imprimir não muda nada no lançamento, então o fechamento do período não bloqueia.
func (s *Service) Documento(ctx context.Context, tipo string, id uuid.UUID, modelo string) (DocumentoLancamento, error) {
	if err := tipoValido(tipo); err != nil {
		return DocumentoLancamento{}, err
	}
	if err := perms.ExigirImpressao(ctx, strings.TrimSuffix(permLanc(tipo, "ver"), ".ver")); err != nil {
		return DocumentoLancamento{}, err
	}
	return s.documento(ctx, tipo, id, modelo)
}

// documento monta os dados sem a trava de impressão: quem envia ao cliente não precisa de «imprimir».
func (s *Service) documento(ctx context.Context, tipo string, id uuid.UUID, modelo string) (DocumentoLancamento, error) {
	if err := tipoValido(tipo); err != nil {
		return DocumentoLancamento{}, err
	}
	if modelo != DocRecibo && modelo != DocFatura {
		return DocumentoLancamento{}, apperr.Invalid(map[string]string{"modelo": "Use recibo ou fatura."})
	}
	if modelo == DocFatura && tipo != Receber {
		return DocumentoLancamento{}, apperr.Invalid(map[string]string{"modelo": "A fatura só existe nas contas a receber."})
	}
	if err := perms.Require(ctx, permLanc(tipo, "ver")); err != nil {
		return DocumentoLancamento{}, err
	}
	var out DocumentoLancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		if x.Status == "cancelado" {
			return apperr.Conflict("Este lançamento está cancelado: não há recibo nem fatura para imprimir.")
		}
		l, err := detalhar(ctx, tx, x)
		if err != nil {
			return err
		}
		out = DocumentoLancamento{Modelo: modelo, Tipo: x.Tipo, Numero: x.Numero, Descricao: x.Descricao, Parcela: x.Parcela, Parcelas: x.Parcelas,
			ParteNome: l.EntidadeNome, Vencimento: l.Vencimento, Competencia: l.Competencia, Status: x.Status, Valor: l.Valor, ValorPago: l.ValorPago,
			Saldo: l.Saldo, Observacao: x.Obs, Baixas: []DocumentoBaixa{}, ParcelasGrupo: []LancamentoParcelaGrupo{}, EmitidoEm: br.HojeData().Format("2006-01-02")}
		recebido := decimal.Zero
		for _, b := range l.Baixas {
			if b.Estornada {
				continue
			}
			out.Baixas = append(out.Baixas, DocumentoBaixa{Data: b.Data, Valor: b.Valor, FormaNome: b.FormaNome, ContaNome: b.ContaNome, AtorNome: b.AtorNome})
			recebido = recebido.Add(decimal.RequireFromString(b.Valor))
			out.DataQuitacao = b.Data
		}
		if modelo == DocRecibo {
			if x.Status != "confirmado" || len(out.Baixas) == 0 {
				return apperr.Conflict("O recibo só é emitido para lançamento quitado. Registre a baixa antes de imprimir.")
			}
			out.ValorRecibo = num.S2(recebido)
		} else {
			out.ValorRecibo = l.Valor
			for _, p := range l.ParcelasGrupo {
				if p.Status != "cancelado" { // parcela cancelada não é cobrada
					out.ParcelasGrupo = append(out.ParcelasGrupo, p)
				}
			}
		}
		out.ValorExtenso = num.Extenso(decimal.RequireFromString(out.ValorRecibo))
		if x.PessoaID != nil {
			var doc *string
			if err := tx.QueryRow(ctx, `SELECT documento FROM pessoas WHERE id = $1`, *x.PessoaID).Scan(&doc); err != nil {
				return err
			}
			out.ParteDocumento = num.Str(doc)
		}
		var cnpj *string
		if err := tx.QueryRow(ctx, `SELECT t.nome, l.nome, l.cnpj FROM tenants t, lojas l WHERE l.id = $1`, x.LojaID).Scan(&out.Empresa, &out.LojaNome, &cnpj); err != nil {
			return err
		}
		out.LojaCNPJ = num.Str(cnpj)
		if out.Logo, err = cadastros.LogoNaTransacao(ctx, tx, s.arquivos, x.LojaID); err != nil {
			return err
		}
		if modelo == DocFatura {
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT config FROM financeiro_config), '{}'::jsonb)`).Scan(&raw); err != nil {
				return err
			}
			var c ConfigFinanceiro
			if err := jsonUnmarshal(raw, &c); err != nil {
				return err
			}
			out.TextoPadrao = strings.TrimSpace(c.TextoFatura)
		}
		return nil
	})
	return out, err
}
