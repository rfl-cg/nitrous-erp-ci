package financeiro

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// CHQ-01: cheques recebidos (pré-datados). A carteira vive na tabela cheques (migration 1280); a baixa da parcela, o estorno e o
// pagamento da conta do fornecedor passam SEMPRE pelo caminho de baixas.go (baixarTx, estornarBaixaTx): nada de saldo em SQL solto.
//
// Estados: em_carteira -> depositado -> compensado, com os desvios devolvido (reabre a parcela e avisa o cliente na venda) e
// repassado (paga uma conta a pagar). A parcela só baixa na compensação (ou no repasse, que a quita com o cheque).

const (
	ChequeEmCarteira = "em_carteira"
	ChequeDepositado = "depositado"
	ChequeCompensado = "compensado"
	ChequeDevolvido  = "devolvido"
	ChequeRepassado  = "repassado"

	// CodigoChequeAntecipado é o 409 de «depositar antes do bom para»: a tela pede a confirmação e repete com confirmar_antecipado.
	CodigoChequeAntecipado = "cheque_antes_do_bom_para"
)

type ChequeInput struct {
	LancamentoID uuid.UUID `json:"lancamento_id" doc:"A parcela a receber que o cheque paga (a loja do cheque é a da parcela)"`
	ClienteID    uuid.UUID `json:"cliente_id" doc:"Cliente que entregou o cheque"`
	Numero       string    `json:"numero" maxLength:"20" doc:"Número do cheque"`
	Banco        string    `json:"banco" maxLength:"60" doc:"Código ou nome do banco"`
	Agencia      string    `json:"agencia,omitempty" required:"false" maxLength:"20" sensivel:"bancario"`
	Conta        string    `json:"conta,omitempty" required:"false" maxLength:"30" sensivel:"bancario"`
	Emitente     string    `json:"emitente" maxLength:"120" doc:"Quem assina o cheque (pode não ser o cliente)"`
	Valor        string    `json:"valor" doc:"Valor do cheque; não excede o saldo da parcela"`
	BomPara      string    `json:"bom_para" doc:"Data combinada para depositar (AAAA-MM-DD)"`
}

type ChequeDepositarInput struct {
	ContaBancariaID     uuid.UUID `json:"conta_bancaria_id" doc:"Conta da empresa onde o cheque é depositado (e onde a parcela é creditada na compensação)"`
	Data                string    `json:"data,omitempty" required:"false" doc:"Dia do depósito (AAAA-MM-DD). Vazio: hoje"`
	ConfirmarAntecipado bool      `json:"confirmar_antecipado,omitempty" required:"false" doc:"Obrigatório para depositar antes do bom para"`
}

type ChequeCompensarInput struct {
	Data string `json:"data,omitempty" required:"false" doc:"Dia em que o banco compensou (AAAA-MM-DD). Vazio: hoje"`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Compensar mesmo havendo cobrança desta conta na maquininha (sem isso, 409 cobranca-na-maquininha)"`
}

type ChequeDevolverInput struct {
	Motivo string `json:"motivo" minLength:"1" maxLength:"300" doc:"Motivo da devolução (ex.: 11 sem fundos, 12 sem fundos na reapresentação, 21 sustado)"`
	Data   string `json:"data,omitempty" required:"false" doc:"Dia da devolução (AAAA-MM-DD). Vazio: hoje"`
}

type ChequeRepassarInput struct {
	CodigoGerente string    `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	LancamentoID  uuid.UUID `json:"lancamento_id" doc:"Conta a pagar do fornecedor que o cheque quita (o valor do cheque não excede o saldo dela)"`
	Data          string    `json:"data,omitempty" required:"false" doc:"Dia do repasse (AAAA-MM-DD). Vazio: hoje"`
}

type ChequeRecebido struct {
	ID                        uuid.UUID  `json:"id"`
	LojaID                    uuid.UUID  `json:"loja_id"`
	LojaNome                  string     `json:"loja_nome"`
	ClienteID                 uuid.UUID  `json:"cliente_id"`
	ClienteNome               string     `json:"cliente_nome"`
	LancamentoID              uuid.UUID  `json:"lancamento_id"`
	LancamentoNumero          int64      `json:"lancamento_numero"`
	LancamentoParcela         string     `json:"lancamento_parcela" doc:"Parcela/parcelas, ex.: 2/3"`
	Numero                    string     `json:"numero"`
	Banco                     string     `json:"banco"`
	Agencia                   string     `json:"agencia" sensivel:"bancario"`
	Conta                     string     `json:"conta" sensivel:"bancario"`
	Emitente                  string     `json:"emitente"`
	Valor                     string     `json:"valor"`
	BomPara                   string     `json:"bom_para"`
	DiasParaBomPara           int        `json:"dias_para_bom_para" doc:"Negativo = o bom para já passou"`
	Status                    string     `json:"status" enum:"em_carteira,depositado,compensado,devolvido,repassado"`
	ContaFinanceiraID         *uuid.UUID `json:"conta_financeira_id"`
	ContaFinanceiraNome       string     `json:"conta_financeira_nome"`
	BaixaID                   *uuid.UUID `json:"baixa_id" doc:"Baixa da parcela (compensação ou repasse); permanece na trilha mesmo depois da devolução"`
	DevolvidoMotivo           string     `json:"devolvido_motivo"`
	Devolucoes                int        `json:"devolucoes" doc:"Quantas vezes o cheque voltou do banco ou do fornecedor"`
	RepassadoLancamentoID     *uuid.UUID `json:"repassado_lancamento_id"`
	RepassadoLancamentoNumero *int64     `json:"repassado_lancamento_numero"`
	DepositadoEm              *string    `json:"depositado_em"`
	CompensadoEm              *string    `json:"compensado_em"`
	DevolvidoEm               *string    `json:"devolvido_em"`
	RepassadoEm               *string    `json:"repassado_em"`
	CriadoEm                  time.Time  `json:"criado_em"`
}

type ChequeStatusSoma struct {
	Status     string `json:"status"`
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
}

type FiltroCheques struct {
	Q          string `query:"q" doc:"Número, emitente, banco ou nome do cliente"`
	LojaID     string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	ClienteID  string `query:"cliente_id"`
	Lancamento string `query:"lancamento_id" doc:"Cheques de uma parcela"`
	Status     string `query:"status" enum:"em_carteira,depositado,compensado,devolvido,repassado," doc:"Vazio: todos"`
	De         string `query:"de" doc:"Bom para inicial (AAAA-MM-DD)"`
	Ate        string `query:"ate" doc:"Bom para final (AAAA-MM-DD)"`
	ValorDe    string `query:"valor_de"`
	ValorAte   string `query:"valor_ate"`
	Sort       string `query:"sort" enum:"bom_para,valor,cliente,numero,status," doc:"Padrão: bom_para"`
	Order      string `query:"order" enum:"asc,desc,"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" minimum:"1" maximum:"500"`
}

type PaginaCheques struct {
	Items   []ChequeRecebido   `json:"items"`
	Total   int                `json:"total"`
	Page    int                `json:"page"`
	PerPage int                `json:"per_page"`
	Soma    string             `json:"soma" doc:"Soma dos valores filtrados"`
	Resumo  []ChequeStatusSoma `json:"resumo" doc:"Quantidade e valor por estado; responde aos filtros, menos o de estado"`
}

type ChequeCarteiraDia struct {
	BomPara    string `json:"bom_para"`
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
	Atrasado   bool   `json:"atrasado" doc:"O bom para já passou e o cheque ainda está na carteira"`
}

// ChequeCarteira é o relatório «Cheques em carteira por data».
type ChequeCarteira struct {
	Dias       []ChequeCarteiraDia `json:"dias"`
	Quantidade int                 `json:"quantidade"`
	Valor      string              `json:"valor"`
}

const chequeFrom = ` FROM cheques c
	JOIN pessoas p ON p.id = c.cliente_id
	JOIN lojas lj ON lj.id = c.loja_id
	JOIN lancamentos l ON l.id = c.lancamento_id
	LEFT JOIN contas_bancarias cb ON cb.id = c.conta_financeira_id
	LEFT JOIN lancamentos rl ON rl.id = c.repassado_lancamento_id`

const chequeSelect = `SELECT c.id, c.loja_id, lj.nome, c.cliente_id, coalesce(nullif(p.razao_social, ''), nullif(p.nome, ''), ''), c.lancamento_id, l.numero, l.parcela, l.parcelas,
	c.numero, c.banco, c.agencia, c.conta, c.emitente, c.valor, c.bom_para, c.status, c.conta_financeira_id, coalesce(cb.nome, ''), c.baixa_id, c.devolvido_motivo, c.devolucoes,
	c.repassado_lancamento_id, rl.numero, c.depositado_em, c.compensado_em, c.devolvido_em, c.repassado_em, c.created_at` + chequeFrom

func dataTexto(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}

func lerCheque(r pgx.CollectableRow) (ChequeRecebido, error) {
	var x ChequeRecebido
	var valor decimal.Decimal
	var bom time.Time
	var parcela, parcelas int
	var dep, comp, dev, rep *time.Time
	if err := r.Scan(&x.ID, &x.LojaID, &x.LojaNome, &x.ClienteID, &x.ClienteNome, &x.LancamentoID, &x.LancamentoNumero, &parcela, &parcelas,
		&x.Numero, &x.Banco, &x.Agencia, &x.Conta, &x.Emitente, &valor, &bom, &x.Status, &x.ContaFinanceiraID, &x.ContaFinanceiraNome, &x.BaixaID, &x.DevolvidoMotivo, &x.Devolucoes,
		&x.RepassadoLancamentoID, &x.RepassadoLancamentoNumero, &dep, &comp, &dev, &rep, &x.CriadoEm); err != nil {
		return x, err
	}
	x.Valor, x.BomPara = num.S2(valor), bom.Format(time.DateOnly)
	x.LancamentoParcela = fmt.Sprintf("%d/%d", parcela, parcelas)
	x.DiasParaBomPara = int(bom.Sub(br.HojeData()).Hours() / 24)
	x.DepositadoEm, x.CompensadoEm, x.DevolvidoEm, x.RepassadoEm = dataTexto(dep), dataTexto(comp), dataTexto(dev), dataTexto(rep)
	return x, nil
}

func obterChequeTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ChequeRecebido, error) {
	rows, err := tx.Query(ctx, chequeSelect+` WHERE c.id = $1`, id)
	if err != nil {
		return ChequeRecebido{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerCheque)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Cheque")
	}
	if err != nil {
		return x, err
	}
	return x, perms.RequireLoja(ctx, tx, x.LojaID)
}

// chequeTravado trava a linha do cheque (nada de duas ações ao mesmo tempo no mesmo cheque) e confere o acesso à loja.
type chequeLinha struct {
	ID                               uuid.UUID
	LojaID, ClienteID, LancamentoID  uuid.UUID
	Numero                           string
	Valor                            decimal.Decimal
	BomPara                          time.Time
	Status                           string
	ContaID, BaixaID, RepasseBaixaID *uuid.UUID
	RepassadoLancamentoID            *uuid.UUID
}

func chequeTravado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (chequeLinha, error) {
	var c chequeLinha
	err := tx.QueryRow(ctx, `SELECT id, loja_id, cliente_id, lancamento_id, numero, valor, bom_para, status, conta_financeira_id, baixa_id, repasse_baixa_id, repassado_lancamento_id
		FROM cheques WHERE id = $1 FOR UPDATE`, id).Scan(&c.ID, &c.LojaID, &c.ClienteID, &c.LancamentoID, &c.Numero, &c.Valor, &c.BomPara, &c.Status, &c.ContaID, &c.BaixaID, &c.RepasseBaixaID, &c.RepassadoLancamentoID)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Cheque")
	}
	if err != nil {
		return c, err
	}
	return c, perms.RequireLoja(ctx, tx, c.LojaID)
}

// exigirCheque: ver/criar/excluir são as permissões do próprio cheque; as ações que mexem na parcela (depositar, compensar, devolver,
// repassar) exigem editar cheques e também baixar, como toda baixa do Financeiro.
func exigirCheque(ctx context.Context, acao string) error {
	if err := perms.Require(ctx, "financeiro.cheques."+acao); err != nil {
		return err
	}
	if acao == "editar" {
		return perms.Require(ctx, "financeiro.baixar")
	}
	return nil
}

func mensagemTransicao(c chequeLinha, acao string) error {
	return apperr.Conflict(fmt.Sprintf("O cheque nº %s está %s e não pode %s.", c.Numero, strings.ReplaceAll(c.Status, "_", " "), acao))
}

// CriarCheque registra o cheque na carteira, ligado à parcela a receber.
func (s *Service) CriarCheque(ctx context.Context, in ChequeInput) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "criar"); err != nil {
		return ChequeRecebido{}, err
	}
	if err := acesso.Preservar(ctx, &in, nil); err != nil { // PERM-17: máscara copiada de outra tela não se grava
		return ChequeRecebido{}, err
	}
	f := apperr.Fields{}
	valor := num.MoedaPositiva(f, "valor", in.Valor)
	bom := num.Data(f, "bom_para", in.BomPara, true)
	numero, banco, emitente := strings.TrimSpace(in.Numero), strings.TrimSpace(in.Banco), strings.TrimSpace(in.Emitente)
	for campo, v := range map[string]string{"numero": numero, "banco": banco, "emitente": emitente} {
		if v == "" {
			f.Add(campo, "Informe este campo.")
		}
	}
	if err := f.Err(); err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "cliente_id", "pessoas", in.ClienteID); err != nil {
			return err
		}
		var papel string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT papel FROM pessoas WHERE id = $1 AND deleted_at IS NULL), '')`, in.ClienteID).Scan(&papel); err != nil {
			return err
		}
		if f["cliente_id"] == "" && papel != "cliente" {
			f.Add("cliente_id", "Escolha um cliente.")
		}
		if x.CanceladoEm != nil || x.saldo().Sign() <= 0 {
			f.Add("lancamento_id", "Esta parcela está cancelada ou já quitada.")
		} else {
			// o que já está em cheque (na carteira ou no banco) ainda não baixou a parcela: soma ao pedido para não passar do saldo
			var comprometido decimal.Decimal
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM cheques WHERE lancamento_id = $1 AND status IN ('em_carteira', 'depositado')`, x.ID).Scan(&comprometido); err != nil {
				return err
			}
			if livre := x.saldo().Sub(comprometido); valor.GreaterThan(livre) {
				f.Add("valor", fmt.Sprintf("O valor excede o saldo da parcela (%s, já descontados os cheques em carteira).", br.Reais(decimal.Max(livre, decimal.Zero))))
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := cadastros.RecusarMesclado(ctx, tx, "cliente_id", &in.ClienteID); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cheques (id, loja_id, cliente_id, lancamento_id, numero, banco, agencia, conta, emitente, valor, bom_para, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			id, x.LojaID, in.ClienteID, x.ID, numero, banco, strings.TrimSpace(in.Agencia), strings.TrimSpace(in.Conta), emitente, valor, *bom, criador); err != nil {
			return db.ConflitoEmCampo(err, "numero", "Este cheque (banco, agência, conta e número) já foi lançado.", "periodo_fechado")
		}
		if err := audit.Log(ctx, tx, "cheque", id, "criado", map[string]any{"numero": numero, "valor": num.S2(valor), "bom_para": in.BomPara, "lancamento_id": x.ID}); err != nil {
			return err
		}
		out, err = obterChequeTx(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ObterCheque(ctx context.Context, id uuid.UUID) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "ver"); err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		out, e = obterChequeTx(ctx, tx, id)
		return
	})
	return out, err
}

var ordenacoesCheque = map[string]string{"bom_para": "c.bom_para", "valor": "c.valor", "cliente": "lower(p.nome)", "numero": "c.numero", "status": "c.status"}

func condicoesCheque(fl FiltroCheques, f apperr.Fields, comStatus bool, lojas []uuid.UUID, filtrar bool) ([]string, []any) {
	c := db.NovasCondicoes("true")
	if filtrar {
		c.Add("c.loja_id = ANY(?)", lojas)
	}
	maps.Copy(f, c.AddIDs(db.ColID{Col: "c.cliente_id", ID: fl.ClienteID}, db.ColID{Col: "c.lancamento_id", ID: fl.Lancamento}))
	if comStatus && fl.Status != "" {
		c.Add("c.status = ?", fl.Status)
	}
	if d := num.Data(f, "de", fl.De, false); d != nil {
		c.Add("c.bom_para >= ?", *d)
	}
	if d := num.Data(f, "ate", fl.Ate, false); d != nil {
		c.Add("c.bom_para <= ?", *d)
	}
	if strings.TrimSpace(fl.ValorDe) != "" {
		c.Add("c.valor >= ?", num.Moeda(f, "valor_de", fl.ValorDe))
	}
	if strings.TrimSpace(fl.ValorAte) != "" {
		c.Add("c.valor <= ?", num.Moeda(f, "valor_ate", fl.ValorAte))
	}
	if q := strings.TrimSpace(fl.Q); q != "" { // sem acento nem caixa, nas colunas que a pessoa reconhece
		c.Add("("+busca.SemAcento("c.emitente")+" LIKE ? OR "+busca.SemAcento("p.nome")+" LIKE ? OR "+busca.SemAcento("p.razao_social")+" LIKE ? OR "+busca.SemAcento("c.numero")+" LIKE ? OR "+busca.SemAcento("c.banco")+" LIKE ?)",
			busca.Contem(busca.Norm(q)))
	}
	return c.Onde, c.Args
}

func (s *Service) ListarCheques(ctx context.Context, fl FiltroCheques) (PaginaCheques, error) {
	if err := exigirCheque(ctx, "ver"); err != nil {
		return PaginaCheques{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaCheques{Items: []ChequeRecebido{}, Resumo: []ChequeStatusSoma{}, Page: page, PerPage: per, Soma: "0.00"}
	f := apperr.Fields{}
	lojas, filtrar, err := s.lojasDoFiltro(ctx, fl.LojaID)
	if err != nil {
		return out, err
	}
	where, args := condicoesCheque(fl, f, true, lojas, filtrar)
	whereResumo, argsResumo := condicoesCheque(fl, f, false, lojas, filtrar)
	if err := f.Err(); err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(c.valor), 0)`+chequeFrom+` WHERE `+strings.Join(where, " AND "), args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		rr, err := tx.Query(ctx, `SELECT c.status, count(*), coalesce(sum(c.valor), 0)`+chequeFrom+` WHERE `+strings.Join(whereResumo, " AND ")+` GROUP BY c.status ORDER BY c.status`, argsResumo...)
		if err != nil {
			return err
		}
		out.Resumo, err = pgx.CollectRows(rr, func(r pgx.CollectableRow) (ChequeStatusSoma, error) {
			var x ChequeStatusSoma
			var v decimal.Decimal
			err := r.Scan(&x.Status, &x.Quantidade, &v)
			x.Valor = num.S2(v)
			return x, err
		})
		if err != nil {
			return err
		}
		ord := ordenacoesCheque[fl.Sort]
		if ord == "" {
			ord = "c.bom_para"
		}
		dir := db.DirecaoDe(fl.Order)
		limite, argsJ := j.SQLParam(len(args) + 1)
		args = append(args, argsJ...)
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC (ordenacoesCheque); limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, chequeSelect+` WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY %s %s, c.numero, c.id%s`, ord, dir, limite), args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerCheque)
		return err
	})
	if out.Items == nil {
		out.Items = []ChequeRecebido{}
	}
	return out, err
}

// Carteira é o relatório «Cheques em carteira por data»: o que ainda não foi depositado, agrupado pelo bom para.
func (s *Service) CarteiraDeCheques(ctx context.Context, lojaID string) (ChequeCarteira, error) {
	if err := exigirCheque(ctx, "ver"); err != nil {
		return ChequeCarteira{}, err
	}
	out := ChequeCarteira{Dias: []ChequeCarteiraDia{}, Valor: "0.00"}
	lojas, filtrar, err := s.lojasDoFiltro(ctx, lojaID)
	if err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.bom_para, count(*), sum(c.valor) FROM cheques c
			WHERE c.status = 'em_carteira' AND (NOT $1 OR c.loja_id = ANY($2)) GROUP BY c.bom_para ORDER BY c.bom_para`, filtrar, lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		total := decimal.Zero
		for rows.Next() {
			var d ChequeCarteiraDia
			var dia time.Time
			var v decimal.Decimal
			if err := rows.Scan(&dia, &d.Quantidade, &v); err != nil {
				return err
			}
			d.BomPara, d.Valor, d.Atrasado = dia.Format(time.DateOnly), num.S2(v), dia.Before(br.HojeData())
			out.Dias = append(out.Dias, d)
			out.Quantidade += d.Quantidade
			total = total.Add(v)
		}
		out.Valor = num.S2(total)
		return rows.Err()
	})
	return out, err
}

// ExcluirCheque apaga um cheque que ainda não saiu da carteira (nada foi baixado nem depositado).
func (s *Service) ExcluirCheque(ctx context.Context, id uuid.UUID) error {
	if err := exigirCheque(ctx, "excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := chequeTravado(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Status != ChequeEmCarteira {
			return mensagemTransicao(c, "ser excluído")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cheques WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cheque", id, "excluido", map[string]any{"numero": c.Numero})
	})
}

func (s *Service) DepositarCheque(ctx context.Context, id uuid.UUID, in ChequeDepositarInput) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "editar"); err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := chequeTravado(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Status != ChequeEmCarteira {
			return mensagemTransicao(c, "ser depositado")
		}
		f := apperr.Fields{}
		data := lerDataOpcional(f, "data", in.Data)
		if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", in.ContaBancariaID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if data.Before(c.BomPara) && !in.ConfirmarAntecipado {
			return apperr.ConflictCode(CodigoChequeAntecipado, fmt.Sprintf("O cheque nº %s é bom para %s. Depositar antes dessa data pode fazer o banco devolvê-lo; confirme para depositar mesmo assim.", c.Numero, br.DataBRDe(c.BomPara)))
		}
		if _, err := tx.Exec(ctx, `UPDATE cheques SET status = 'depositado', conta_financeira_id = $2, depositado_em = $3, updated_at = now() WHERE id = $1`, id, in.ContaBancariaID, data); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cheque", id, "depositado", map[string]any{"conta_bancaria_id": in.ContaBancariaID, "data": data.Format(time.DateOnly), "antecipado": data.Before(c.BomPara)}); err != nil {
			return err
		}
		out, err = obterChequeTx(ctx, tx, id)
		return err
	})
	return out, err
}

// CompensarCheque: o banco compensou. A parcela é baixada aqui, pelo caminho de sempre (baixarTx), na conta onde o cheque foi depositado.
func (s *Service) CompensarCheque(ctx context.Context, id uuid.UUID, in ChequeCompensarInput) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "editar"); err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := chequeTravado(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Status != ChequeDepositado {
			return mensagemTransicao(c, "ser compensado")
		}
		f := apperr.Fields{}
		data := lerDataOpcional(f, "data", in.Data)
		if err := f.Err(); err != nil {
			return err
		}
		baixa, err := baixarTx(ctx, tx, Receber, c.LancamentoID, LancamentoBaixaInput{Data: data.Format(time.DateOnly), Valor: num.S2(c.Valor), ContaBancariaID: c.ContaID,
			Observacao: "Cheque nº " + c.Numero + " compensado", ConfirmarMaquininha: in.ConfirmarMaquininha})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cheques SET status = 'compensado', baixa_id = $2, compensado_em = $3, updated_at = now() WHERE id = $1`, id, baixa, data); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cheque", id, "compensado", map[string]any{"baixa_id": baixa, "data": data.Format(time.DateOnly)}); err != nil {
			return err
		}
		out, err = obterChequeTx(ctx, tx, id)
		return err
	})
	return out, err
}

// DevolverCheque: o banco (ou o fornecedor) devolveu o cheque. A baixa da parcela é estornada pelo caminho de sempre (a baixa antiga
// continua na trilha, marcada como estornada), a parcela reabre e o cliente ganha o aviso que aparece na venda (pessoas.aviso_venda).
func (s *Service) DevolverCheque(ctx context.Context, id uuid.UUID, in ChequeDevolverInput) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "editar"); err != nil {
		return ChequeRecebido{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	f := apperr.Fields{}
	if motivo == "" {
		f.Add("motivo", "Informe o motivo da devolução.")
	}
	data := lerDataOpcional(f, "data", in.Data)
	if err := f.Err(); err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := chequeTravado(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Status != ChequeDepositado && c.Status != ChequeCompensado && c.Status != ChequeRepassado {
			return mensagemTransicao(c, "ser devolvido")
		}
		if c.RepasseBaixaID != nil && c.RepassadoLancamentoID != nil {
			if err := s.EstornarPagamentoEmTx(ctx, tx, *c.RepassadoLancamentoID, *c.RepasseBaixaID); err != nil {
				return err
			}
		}
		if c.BaixaID != nil {
			if err := s.EstornarBaixaEmTx(ctx, tx, c.LancamentoID, *c.BaixaID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE cheques SET status = 'devolvido', devolvido_motivo = $2, devolvido_em = $3, devolucoes = devolucoes + 1, updated_at = now() WHERE id = $1`, id, motivo, data); err != nil {
			return err
		}
		// o aviso novo vai à frente: o limite de 300 caracteres corta o texto mais antigo, nunca o da devolução de agora
		aviso := fmt.Sprintf("Cheque nº %s devolvido em %s: %s", c.Numero, br.DataBRDe(data), motivo)
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET aviso_venda = left(CASE WHEN coalesce(aviso_venda, '') = '' THEN $2 ELSE $2 || ' | ' || aviso_venda END, 300) WHERE id = $1`, c.ClienteID, aviso); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cheque", id, "devolvido", map[string]any{"motivo": motivo, "data": data.Format(time.DateOnly), "baixa_estornada": c.BaixaID}); err != nil {
			return err
		}
		out, err = obterChequeTx(ctx, tx, id)
		return err
	})
	return out, err
}

// RepassarCheque entrega o cheque a um fornecedor: ele quita a conta a pagar e a parcela do cliente pelo caminho de baixa de sempre, mas
// as duas baixas ficam SEM conta bancária (conta_id nulo): nenhum dinheiro passa pelo banco, então nenhum saldo, fluxo por conta ou
// conciliação muda.
func (s *Service) RepassarCheque(ctx context.Context, id uuid.UUID, in ChequeRepassarInput) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "editar"); err != nil {
		return ChequeRecebido{}, err
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := chequeTravado(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Status != ChequeEmCarteira {
			return mensagemTransicao(c, "ser repassado")
		}
		f := apperr.Fields{}
		data := lerDataOpcional(f, "data", in.Data)
		if err := f.Err(); err != nil {
			return err
		}
		pagar, err := carregar(ctx, tx, Pagar, in.LancamentoID, true)
		if err != nil {
			return err
		}
		if pagar.CanceladoEm != nil || pagar.saldo().Sign() <= 0 {
			return apperr.Invalid(map[string]string{"lancamento_id": "Esta conta a pagar está cancelada ou já quitada."})
		}
		if c.Valor.GreaterThan(pagar.saldo()) {
			return apperr.Invalid(map[string]string{"lancamento_id": fmt.Sprintf("O cheque (%s) excede o saldo da conta a pagar (%s).", br.Reais(c.Valor), br.Reais(pagar.saldo()))})
		}
		obs := "Cheque nº " + c.Numero + " repassado"
		baixaPagar, err := s.BaixarSemContaEmTx(ctx, tx, Pagar, pagar.ID, LancamentoBaixaInput{Data: data.Format(time.DateOnly), Valor: num.S2(c.Valor), Observacao: obs})
		if err != nil {
			return err
		}
		baixaReceber, err := s.BaixarSemContaEmTx(ctx, tx, Receber, c.LancamentoID, LancamentoBaixaInput{Data: data.Format(time.DateOnly), Valor: num.S2(c.Valor), Observacao: obs})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cheques SET status = 'repassado', repassado_lancamento_id = $2, repasse_baixa_id = $3, baixa_id = $4, repassado_em = $5, updated_at = now() WHERE id = $1`,
			id, pagar.ID, baixaPagar, baixaReceber, data); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cheque", id, "repassado", map[string]any{"lancamento_pagar_id": pagar.ID, "data": data.Format(time.DateOnly)}); err != nil {
			return err
		}
		out, err = obterChequeTx(ctx, tx, id)
		return err
	})
	return out, err
}

// MaxDevolucoesParaReapresentar: alínea 11 do banco permite reapresentar o cheque uma vez; a segunda devolução é definitiva.
const MaxDevolucoesParaReapresentar = 1

// ReapresentarCheque devolve à carteira um cheque devolvido (alínea 11, sem fundos) para depositar de novo. A trilha fica: as baixas
// estornadas continuam no lançamento, o histórico do cheque tem cada devolução e o contador `devolucoes` conta as idas e vindas.
func (s *Service) ReapresentarCheque(ctx context.Context, id uuid.UUID) (ChequeRecebido, error) {
	if err := exigirCheque(ctx, "editar"); err != nil {
		return ChequeRecebido{}, err
	}
	var out ChequeRecebido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := chequeTravado(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Status != ChequeDevolvido {
			return mensagemTransicao(c, "ser reapresentado")
		}
		var devolucoes int
		if err := tx.QueryRow(ctx, `SELECT devolucoes FROM cheques WHERE id = $1`, id).Scan(&devolucoes); err != nil {
			return err
		}
		if devolucoes > MaxDevolucoesParaReapresentar {
			return apperr.Conflict(fmt.Sprintf("O cheque nº %s já foi devolvido %d vezes e não pode ser reapresentado novamente.", c.Numero, devolucoes))
		}
		x, err := carregar(ctx, tx, Receber, c.LancamentoID, true)
		if err != nil {
			return err
		}
		var comprometido decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM cheques WHERE lancamento_id = $1 AND status IN ('em_carteira', 'depositado') AND id <> $2`, x.ID, id).Scan(&comprometido); err != nil {
			return err
		}
		if x.CanceladoEm != nil || c.Valor.GreaterThan(x.saldo().Sub(comprometido)) {
			return apperr.Conflict("A parcela não tem mais saldo livre para este cheque (foi cancelada, quitada ou coberta por outro cheque).")
		}
		if _, err := tx.Exec(ctx, `UPDATE cheques SET status = 'em_carteira', baixa_id = NULL, repasse_baixa_id = NULL, repassado_lancamento_id = NULL,
				conta_financeira_id = NULL, depositado_em = NULL, compensado_em = NULL, repassado_em = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cheque", id, "reapresentado", map[string]any{"devolucoes": devolucoes}); err != nil {
			return err
		}
		out, err = obterChequeTx(ctx, tx, id)
		return err
	})
	return out, err
}
