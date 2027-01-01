package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Pix cobrança (cob) com QR dinâmico pela API do banco (F-20): diferente do QR estático da F-08, o banco sabe de qual cobrança veio o
// pagamento (txid) e avisa pelo webhook; a baixa usa o mesmo código das baixas do Financeiro.

type BancoAPIPixInput struct {
	LancamentoID uuid.UUID `json:"lancamento_id" doc:"Conta a receber em aberto: o Pix é gerado com o saldo dela"`
	ExpiraSeg    int       `json:"expiracao_segundos,omitempty" required:"false" minimum:"60" maximum:"2678400" doc:"Validade do QR. Padrão: 24 horas"`
	// MP-04d: como no boleto
	ConfirmarLinkAtivo bool `json:"confirmar_link_pagamento_ativo,omitempty" required:"false" doc:"Gera o Pix mesmo com link de pagamento ativo para a conta (nada é cancelado). Apenas por uma pessoa, na tela"`
}

type BancoAPIPix struct {
	ID           uuid.UUID  `json:"id"`
	LancamentoID uuid.UUID  `json:"lancamento_id"`
	TxID         string     `json:"txid"`
	Valor        string     `json:"valor"`
	Situacao     string     `json:"situacao" enum:"ativa,paga,expirada,cancelada"`
	CopiaECola   string     `json:"copia_e_cola" doc:"Pix copia e cola (o mesmo texto do QR dinâmico)"`
	ExpiraEm     time.Time  `json:"expira_em"`
	PagoEm       string     `json:"pago_em"`
	ValorPago    string     `json:"valor_pago"`
	BaixaID      *uuid.UUID `json:"baixa_id"`
	ContaNome    string     `json:"conta_nome"`
	Mensagem     string     `json:"mensagem" doc:"Aviso, por exemplo valor pago diferente do saldo (nenhuma baixa é registrada)"`
}

const pixAPICols = `p.id, p.lancamento_id, p.txid, p.valor, p.situacao, p.copia_e_cola, p.expira_em, p.pago_em, p.valor_pago, p.baixa_id, cb.nome`

func lerPixAPI(r pgx.CollectableRow) (BancoAPIPix, error) {
	var p BancoAPIPix
	var valor decimal.Decimal
	var vp *decimal.Decimal
	var pago *time.Time
	err := r.Scan(&p.ID, &p.LancamentoID, &p.TxID, &valor, &p.Situacao, &p.CopiaECola, &p.ExpiraEm, &pago, &vp, &p.BaixaID, &p.ContaNome)
	p.Valor, p.PagoEm = num.S2(valor), num.DStr(pago)
	if vp != nil {
		p.ValorPago = num.S2(*vp)
	}
	return p, err
}

func (s *Service) obterPixAPI(ctx context.Context, tx pgx.Tx, id uuid.UUID) (BancoAPIPix, error) {
	rows, err := tx.Query(ctx, `SELECT `+pixAPICols+` FROM banco_api_pix p JOIN contas_bancarias cb ON cb.id = p.conta_bancaria_id WHERE p.id = $1`, id)
	if err != nil {
		return BancoAPIPix{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, lerPixAPI)
	if err == pgx.ErrNoRows {
		return p, apperr.NotFound("Cobrança Pix")
	}
	return p, err
}

// EmitirPixAPI cria o QR dinâmico do saldo de uma conta a receber. Pedir de novo, com o QR ainda ativo e o mesmo saldo, devolve o mesmo.
func (s *Service) EmitirPixAPI(ctx context.Context, in BancoAPIPixInput) (BancoAPIPix, error) {
	// cria uma cobrança em nome da empresa no banco: quem só vê não emite
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return BancoAPIPix{}, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "criar")+"|"+permLanc(Receber, "editar")); err != nil {
		return BancoAPIPix{}, err
	}
	if err := s.bancos.pronto(); err != nil {
		return BancoAPIPix{}, err
	}
	exp := in.ExpiraSeg
	if exp <= 0 {
		exp = 86400
	}
	var out BancoAPIPix
	var c *conexaoRow
	var pixID uuid.UUID
	var txid, chave string
	var valor decimal.Decimal
	var devedorNome, devedorDoc string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
			return err
		}
		switch {
		case x.CanceladoEm != nil:
			return apperr.Conflict("Este lançamento está cancelado.")
		case x.saldo().Sign() <= 0:
			return apperr.Conflict("Este lançamento já está quitado: não há saldo para cobrar.")
		}
		if err := naMaquininhaImpede(ctx, tx, x.ID, "emitir o Pix"); err != nil {
			return err
		}
		contaID := x.ContaID
		c, err = conexaoDaConta(ctx, tx, contaID, false)
		if err != nil {
			return err
		}
		if c == nil || !c.Ativo || !c.UsaPix { // outra conta da loja com a integração e a chave
			err = tx.QueryRow(ctx, `SELECT b.id FROM banco_api_conexoes k JOIN contas_bancarias b ON b.id = k.conta_bancaria_id
				WHERE k.ativo AND k.usa_pix AND b.ativo AND b.pix_chave <> '' AND EXISTS (SELECT 1 FROM conta_bancaria_lojas z WHERE z.conta_id = b.id AND z.loja_id = $1)
				ORDER BY b.nome LIMIT 1`, x.LojaID).Scan(&contaID)
			if err == pgx.ErrNoRows {
				return apperr.Conflict("Nenhuma conta desta loja tem a integração por API com Pix ativada e uma chave Pix cadastrada.")
			}
			if err != nil {
				return err
			}
			if c, err = conexaoDaConta(ctx, tx, contaID, false); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT pix_chave FROM contas_bancarias WHERE id = $1`, contaID).Scan(&chave); err != nil {
			return err
		}
		if chave == "" {
			return apperr.Conflict("A conta não tem chave Pix cadastrada (Contas bancárias › Chave Pix): o banco exige a chave para criar a cobrança.")
		}
		var existente uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM banco_api_pix WHERE lancamento_id = $1 AND situacao = 'ativa' AND expira_em > now() + interval '5 minutes' AND valor = $2 AND copia_e_cola <> ''
			ORDER BY created_at DESC LIMIT 1`, in.LancamentoID, x.saldo()).Scan(&existente)
		if err == nil {
			out, err = s.obterPixAPI(ctx, tx, existente)
			pixID = uuid.Nil
			return err
		}
		if err != pgx.ErrNoRows {
			return err
		}
		// devolver o QR já ativo não pergunta: nada novo é cobrado
		if err := conferirLinkAtivo(ctx, tx, x.ID, in.ConfirmarLinkAtivo, "o Pix"); err != nil {
			return err
		}
		valor = x.saldo()
		txid = strings.ReplaceAll(uuid.NewString(), "-", "")
		pixID = uuid.Must(uuid.NewV7())
		if x.PessoaID != nil {
			if p, e := carregarPagador(ctx, tx, *x.PessoaID); e == nil && conferirPagador(p) == nil { // sem devedor quando o documento não serve (CNPJ com letras)
				devedorNome, devedorDoc = p.Nome, p.Documento
			}
		}
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		_, err = tx.Exec(ctx, `INSERT INTO banco_api_pix (id, tenant_id, loja_id, conexao_id, conta_bancaria_id, lancamento_id, txid, valor, copia_e_cola, expira_em, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, '', now() + make_interval(secs => $8), $9)`, pixID, x.LojaID, c.ID, contaID, in.LancamentoID, txid, valor, exp, criador)
		return err
	})
	if err != nil || pixID == uuid.Nil {
		return out, err
	}
	_, banco, err := s.clienteDaConexao(c, "pix")
	if err == nil {
		cx, cancela := context.WithTimeout(ctx, 30*time.Second)
		defer cancela()
		var pix bancoapi.Pix
		pix, err = banco.CriarPix(cx, bancoapi.PixPedido{TxID: txid, Valor: valor, Chave: chave, ExpiraSeg: exp, DevedorNome: devedorNome, DevedorDoc: devedorDoc,
			Solicitacao: fmt.Sprintf("Pagamento %s", num.S2(valor))})
		if err != nil {
			err = erroDoBanco(err)
		} else if pix.CopiaECola == "" {
			err = apperr.Conflict("O banco não devolveu o Pix copia e cola.")
		} else {
			err = s.db.Tx(ctx, func(tx pgx.Tx) error {
				if _, e := tx.Exec(ctx, `UPDATE banco_api_pix SET copia_e_cola = $2, updated_at = now() WHERE id = $1`, pixID, pix.CopiaECola); e != nil {
					return e
				}
				if e := audit.Log(ctx, tx, "lancamento", in.LancamentoID, "pix_api_gerado", map[string]any{"txid": txid, "valor": num.S2(valor)}); e != nil {
					return e
				}
				var e error
				out, e = s.obterPixAPI(ctx, tx, pixID)
				return e
			})
			return out, err
		}
	}
	_ = s.db.TxRegistrando(ctx, "financeiro.pix.apaga_cobranca_recusada", func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `DELETE FROM banco_api_pix WHERE id = $1`, pixID)
		return e
	})
	return out, err
}

// ListarPixAPI lista as cobranças Pix de um lançamento.
func (s *Service) ListarPixAPI(ctx context.Context, lancamentoID uuid.UUID) ([]BancoAPIPix, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return nil, err
	}
	out := []BancoAPIPix{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM lancamentos WHERE id = $1 AND deleted_at IS NULL`, lancamentoID).Scan(&loja); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+pixAPICols+` FROM banco_api_pix p JOIN contas_bancarias cb ON cb.id = p.conta_bancaria_id WHERE p.lancamento_id = $1 AND p.copia_e_cola <> '' ORDER BY p.created_at DESC`, lancamentoID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, lerPixAPI)
		return err
	})
	if out == nil {
		out = []BancoAPIPix{}
	}
	return out, err
}

// ConsultarPixAPI pergunta ao banco se a cobrança foi paga e baixa o recebimento quando o valor confere.
func (s *Service) ConsultarPixAPI(ctx context.Context, id uuid.UUID) (BancoAPIPix, error) {
	// a consulta pode baixar o recebimento: exige poder baixar (a rotina de fundo chama sincronizarPixAPI direto)
	if err := exigir(ctx, Receber, "baixar"); err != nil {
		return BancoAPIPix{}, err
	}
	if _, err := s.sincronizarPixAPI(ctx, id, true); err != nil {
		return BancoAPIPix{}, err
	}
	var out BancoAPIPix
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { out, e = s.obterPixAPI(ctx, tx, id); return })
	return out, err
}

type pixAPIRow struct {
	ID, ConexaoID, LancID, ContaID, LojaID uuid.UUID
	TxID, Situacao                         string
	Valor                                  decimal.Decimal
	ExpiraEm                               time.Time
}

func carregarPixAPI(ctx context.Context, tx pgx.Tx, where string, arg any) (*pixAPIRow, error) {
	var p pixAPIRow
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg
	err := tx.QueryRow(ctx, `SELECT id, conexao_id, lancamento_id, conta_bancaria_id, loja_id, txid, situacao, valor, expira_em FROM banco_api_pix WHERE `+where+` AND copia_e_cola <> '' FOR UPDATE`, arg).
		Scan(&p.ID, &p.ConexaoID, &p.LancID, &p.ContaID, &p.LojaID, &p.TxID, &p.Situacao, &p.Valor, &p.ExpiraEm)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &p, err
}

// sincronizarPixAPI consulta o banco (a única fonte) e aplica. Devolve o resultado: baixado, conferencia, ignorado ou vazio.
func (s *Service) sincronizarPixAPI(ctx context.Context, id uuid.UUID, exigirAcesso bool) (string, error) {
	var p *pixAPIRow
	var c *conexaoRow
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if p, err = carregarPixAPI(ctx, tx, "id = $1", id); err != nil || p == nil {
			return err
		}
		if exigirAcesso {
			if err := perms.RequireLoja(ctx, tx, p.LojaID); err != nil {
				return err
			}
		}
		c, err = conexaoPorID(ctx, tx, p.ConexaoID)
		return err
	})
	if err != nil {
		return "", err
	}
	if p == nil {
		return "", apperr.NotFound("Cobrança Pix")
	}
	_, banco, err := s.clienteDaConexao(c, "pix")
	if err != nil {
		return "", err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	pix, errBanco := banco.ConsultarPix(cx, p.TxID)
	if errBanco != nil {
		return "", erroDoBanco(errBanco)
	}
	var resultado string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		resultado, _, e = s.aplicarPixAPI(ctx, tx, p.ID, pix)
		return e
	})
	return resultado, err
}

// aplicarPixAPI aplica o que o banco disse da cobrança Pix. Pago com o valor do saldo: baixa. Qualquer outra diferença: nada é
// baixado e o aviso fica registrado, para o usuário conferir (a baixa manual e a conciliação do extrato continuam valendo).
func (s *Service) aplicarPixAPI(ctx context.Context, tx pgx.Tx, id uuid.UUID, pix bancoapi.Pix) (resultado, msg string, err error) {
	p, err := carregarPixAPI(ctx, tx, "id = $1", id)
	if err != nil || p == nil {
		return "", "", err
	}
	if p.Situacao == "paga" || p.Situacao == "cancelada" {
		return "ignorado", "", nil
	}
	switch pix.Status {
	case "ativa":
		return "", "", nil
	case "concluida":
	default: // removida_*: o banco desfez a cobrança
		if _, err := tx.Exec(ctx, `UPDATE banco_api_pix SET situacao = 'cancelada', updated_at = now() WHERE id = $1`, id); err != nil {
			return "", "", err
		}
		return "ignorado", "A cobrança Pix foi removida no banco.", nil
	}
	quando := br.HojeData()
	if !pix.PagoEm.IsZero() {
		quando = br.DiaEmBrasilia(pix.PagoEm)
	}
	liquido := pix.ValorPago.Sub(pix.Devolvido) // devolução (total ou parcial) tira o dinheiro: o que sobra é o que vale
	if _, err := tx.Exec(ctx, `UPDATE banco_api_pix SET valor_pago = $2, end_to_end = $3, pago_em = $4, updated_at = now() WHERE id = $1`, id, liquido, pix.EndToEnd, quando); err != nil {
		return "", "", err
	}
	lanc, err := carregar(ctx, tx, Receber, p.LancID, true)
	if err != nil {
		return "", "", err
	}
	if lanc.CanceladoEm != nil || !lanc.saldo().Equal(p.Valor) || !liquido.Equal(p.Valor) {
		dev := ""
		if pix.Devolvido.IsPositive() {
			dev = " (com devolução de " + num.S2(pix.Devolvido) + ")"
		}
		return "conferencia", "O Pix foi pago, mas o valor ou o saldo do lançamento não confere com a cobrança (" + num.S2(liquido) + " líquido" + dev + ", " + num.S2(p.Valor) + " cobrado): nenhuma baixa foi registrada. Confira e baixe manualmente.", nil
	}
	var bid uuid.UUID
	e := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
		var err error
		bid, err = registrarBaixa(ctx, sp, lanc, valoresBaixa{data: quando, valor: p.Valor, conta: &p.ContaID, obs: "Pix " + p.TxID + " (API do banco)"})
		return err
	})
	if e != nil {
		if ae, ok := apperr.As(e); ok && !db.FalhaDoSavepoint(e) {
			return "conferencia", "Não foi possível registrar a baixa automaticamente: " + mensagemDe(ae), nil
		}
		return "", "", e
	}
	if _, err := tx.Exec(ctx, `UPDATE banco_api_pix SET situacao = 'paga', baixa_id = $2, updated_at = now() WHERE id = $1`, id, bid); err != nil {
		return "", "", err
	}
	return "baixado", "", audit.Log(ctx, tx, "lancamento", p.LancID, "pix_api_pago", map[string]any{"txid": p.TxID, "valor": num.S2(p.Valor), "baixa_id": bid})
}
