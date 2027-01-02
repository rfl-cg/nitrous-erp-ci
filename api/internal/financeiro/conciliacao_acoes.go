package financeiro

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Ações sobre uma linha do extrato. Toda ação trava a linha primeiro (FOR UPDATE), depois o lançamento; essa ordem
// única evita impasse e garante que duas pessoas conciliando a mesma linha ao mesmo tempo não deem baixa em dobro:
// a segunda espera, vê a linha já conciliada e recebe um conflito.

type linhaTravada struct {
	ExtratoLinhaBancaria
	contaID uuid.UUID
}

// travarLinha é o funil de toda ação sobre uma linha do extrato. Todas elas exigem dar baixa; a permissão vem ANTES do
// SELECT … FOR UPDATE (SEG-48: quem não pode baixar não trava a linha nem vê 404/409 no lugar de 403). A permissão de ver
// do tipo depende da linha (entrada = a receber, saída = a pagar) e continua no exigir de quem chama.
func travarLinha(ctx context.Context, tx pgx.Tx, extratoID, linhaID uuid.UUID) (linhaTravada, error) {
	if err := perms.Require(ctx, permBaixar); err != nil {
		return linhaTravada{}, err
	}
	rows, err := tx.Query(ctx, linhaSelect+` WHERE x.id = $1 AND x.extrato_id = $2 FOR UPDATE OF x`, linhaID, extratoID)
	if err != nil {
		return linhaTravada{}, err
	}
	l, err := pgx.CollectExactlyOneRow(rows, lerLinhaExtrato)
	if err == pgx.ErrNoRows {
		return linhaTravada{}, apperr.NotFound("Linha do extrato")
	}
	if err != nil {
		return linhaTravada{}, err
	}
	var conta, loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT x.conta_id, e.loja_id FROM extrato_linhas x JOIN extratos e ON e.id = x.extrato_id WHERE x.id = $1`, linhaID).Scan(&conta, &loja); err != nil {
		return linhaTravada{}, err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil { // S-04: a linha é da loja do extrato
		return linhaTravada{}, err
	}
	return linhaTravada{l, conta}, nil
}

func (l linhaTravada) tipo() string { return tipoDaLinha(l.valor) }

// relida devolve a linha como ficou, com o lançamento ligado.
func relida(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ExtratoLinhaBancaria, error) {
	rows, err := tx.Query(ctx, linhaSelect+` WHERE x.id = $1`, id)
	if err != nil {
		return ExtratoLinhaBancaria{}, err
	}
	l, err := pgx.CollectExactlyOneRow(rows, lerLinhaExtrato)
	if err != nil {
		return l, err
	}
	return l, ligar(ctx, tx, []*ExtratoLinhaBancaria{&l})
}

func jaResolvida(l linhaTravada) error {
	switch l.Situacao {
	case "conciliada":
		return apperr.Conflict("Esta linha já foi conciliada. Desfaça a conciliação para conciliar novamente.")
	case "ignorada":
		return apperr.Conflict("Esta linha foi ignorada. Desfaça para conciliar.")
	}
	return nil
}

func marcarConciliada(ctx context.Context, tx pgx.Tx, l linhaTravada, lancID uuid.UUID, baixaID *uuid.UUID, baixaCriada, lancCriado bool, regra string, regraID *uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE extrato_linhas SET situacao = 'conciliada', lancamento_id = $2, baixa_id = $3, baixa_criada = $4, lancamento_criado = $5,
			regra = $6, regra_id = $8, resolvida_em = now(), resolvida_por = $7 WHERE id = $1`, l.ID, lancID, baixaID, baixaCriada, lancCriado, regra, authctx.Atual(ctx).Nome, regraID)
	return db.UnicaEmConflito(err, "Esta baixa já está vinculada a outra linha de extrato.", "extrato_linhas_baixa_uq")
}

// baixaAtiva devolve a baixa mais recente ainda ativa do lançamento (a que acabou de ser dada, com o lançamento travado).
func baixaAtiva(ctx context.Context, tx pgx.Tx, lancID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL ORDER BY created_at DESC LIMIT 1`, lancID).Scan(&id)
	return id, err
}

// ConciliarLinha casa a linha do banco com um lançamento: dá a baixa nele com a data e o valor do banco, na conta do
// extrato, ou, com baixa_id, liga a linha a uma baixa que já existia.
func (s *Service) ConciliarLinha(ctx context.Context, extratoID, linhaID uuid.UUID, in ConciliarLinhaInput) (ExtratoLinhaBancaria, error) {
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ExtratoLinhaBancaria{}, err
	}
	var out ExtratoLinhaBancaria
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := travarLinha(ctx, tx, extratoID, linhaID)
		if err != nil {
			return err
		}
		if err := s.conciliarTx(ctx, tx, extratoID, l, in, decimal.Zero, nil); err != nil {
			return err
		}
		out, err = relida(ctx, tx, l.ID)
		return err
	})
	return out, err
}

// conciliarTx é o miolo da conciliação de uma linha já travada (a ordem de travas é a de sempre: linha, depois lançamento).
// tol > 0 aceita uma diferença de até tol entre o saldo do lançamento e o valor do banco: a baixa quita o saldo e a
// diferença entra como desconto (o banco levou menos) ou juros (levou mais). regraID marca a regra salva que escolheu.
func (s *Service) conciliarTx(ctx context.Context, tx pgx.Tx, extratoID uuid.UUID, l linhaTravada, in ConciliarLinhaInput, tol decimal.Decimal, regraID *uuid.UUID) error {
	if err := exigir(ctx, l.tipo(), "baixar"); err != nil {
		return err
	}
	if err := jaResolvida(l); err != nil {
		return err
	}
	x, err := carregar(ctx, tx, "", in.LancamentoID, true)
	if err != nil {
		return err
	}
	if x.Tipo != l.tipo() {
		return apperr.Invalid(map[string]string{"lancamento_id": "Uma entrada do banco concilia com uma conta a receber; uma saída, com uma conta a pagar."})
	}
	valor := l.valor.Abs()
	regra := in.Regra
	if regra == "" {
		regra = "manual"
	}
	if in.BaixaID != nil {
		var efeito decimal.Decimal
		var conta uuid.UUID
		var estornada bool
		err := tx.QueryRow(ctx, `SELECT `+efeitoBaixaSQL+`, coalesce(b.conta_id, '00000000-0000-0000-0000-000000000000'::uuid), b.estornada_em IS NOT NULL
			FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.id = $1 AND b.lancamento_id = $2 FOR UPDATE OF b`, in.BaixaID, x.ID).Scan(&efeito, &conta, &estornada)
		if err == pgx.ErrNoRows {
			return apperr.Invalid(map[string]string{"baixa_id": "Esta baixa não pertence ao lançamento escolhido."})
		}
		if err != nil {
			return err
		}
		switch {
		case estornada:
			return apperr.Conflict("Esta baixa foi estornada.")
		case conta != l.contaID:
			return apperr.Invalid(map[string]string{"baixa_id": "Esta baixa foi dada em outra conta bancária."})
		case !efeito.Equal(l.valor): // com sinal: o efeito da conta a pagar é negativo, como a saída do banco; entrada não casa com saída
			return apperr.Invalid(map[string]string{"baixa_id": fmt.Sprintf("A baixa movimentou %s, mas o banco mostra %s.", br.Reais(efeito.Abs()), br.Reais(valor))})
		}
		var emItem bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM extrato_linha_itens WHERE baixa_id = $1)`, in.BaixaID).Scan(&emItem); err != nil {
			return err
		}
		if emItem {
			return apperr.Conflict("Esta baixa já está vinculada a outra linha de extrato.")
		}
		if err := marcarConciliada(ctx, tx, l, x.ID, in.BaixaID, false, false, regra, regraID); err != nil {
			return err
		}
	} else {
		if x.TransfID != nil {
			return apperr.Conflict("Este lançamento é de uma transferência entre contas e é criado já quitado: vincule a linha à baixa dele.")
		}
		if x.CanceladoEm != nil {
			return apperr.Conflict("Este lançamento está cancelado.")
		}
		if x.saldo().Sign() <= 0 {
			return apperr.Conflict("Este lançamento já está quitado. Se a baixa dele é a desta linha do banco, vincule a linha a essa baixa.")
		}
		obs := "Conciliação bancária: " + l.Descricao
		vb := valoresBaixa{data: l.data, valor: valor}
		if diff := x.saldo().Sub(valor); tol.IsPositive() && !diff.IsZero() && diff.Abs().LessThanOrEqual(tol) {
			vb.valor = x.saldo()
			if diff.IsPositive() {
				vb.desconto = diff
			} else {
				vb.juros = diff.Neg()
			}
			obs += " (diferença de " + br.Reais(diff.Abs()) + " dentro da tolerância)"
		}
		if valor.GreaterThan(x.saldo()) && vb.juros.IsZero() {
			return apperr.Invalid(map[string]string{"lancamento_id": fmt.Sprintf("O extrato informa %s, acima do saldo em aberto do lançamento (%s). Registre a baixa com juros e multa pelo lançamento e vincule a linha à baixa.", br.Reais(valor), br.Reais(x.saldo()))})
		}
		if r := []rune(obs); len(r) > 500 {
			obs = string(r[:500])
		}
		conta := l.contaID
		vb.conta, vb.obs = &conta, obs
		if err := confirmarBaixaNaMaquininha(ctx, tx, x.ID, in.ConfirmarMaquininha); err != nil {
			return err
		}
		if _, err := registrarBaixa(ctx, tx, x, vb); err != nil {
			return err
		}
		baixa, err := baixaAtiva(ctx, tx, x.ID)
		if err != nil {
			return err
		}
		if err := marcarConciliada(ctx, tx, l, x.ID, &baixa, true, false, regra, regraID); err != nil {
			return err
		}
	}
	if err := audit.Log(ctx, tx, "extrato", extratoID, "linha_conciliada", map[string]any{"linha": l.ID, "lancamento": x.Numero, "valor": num.S2(valor), "baixa_nova": in.BaixaID == nil}); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", x.ID, "conciliado", map[string]any{"extrato": extratoID, "linha": l.ID})
}

// CriarLancamentoDaLinha cria o lançamento a partir da linha (valor, data e texto do banco) e já o baixa, na conta do extrato.
func (s *Service) CriarLancamentoDaLinha(ctx context.Context, extratoID, linhaID uuid.UUID, in CriarLancamentoLinhaInput) (ExtratoLinhaBancaria, error) {
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ExtratoLinhaBancaria{}, err
	}
	var out ExtratoLinhaBancaria
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := travarLinha(ctx, tx, extratoID, linhaID)
		if err != nil {
			return err
		}
		if err := s.criarDaLinhaTx(ctx, tx, extratoID, l, in, "nova", nil); err != nil {
			return err
		}
		out, err = relida(ctx, tx, l.ID)
		return err
	})
	return out, err
}

// criarDaLinhaTx é o miolo de CriarLancamentoDaLinha para uma linha já travada.
func (s *Service) criarDaLinhaTx(ctx context.Context, tx pgx.Tx, extratoID uuid.UUID, l linhaTravada, in CriarLancamentoLinhaInput, regra string, regraID *uuid.UUID) error {
	tipo := l.tipo()
	if err := exigir(ctx, tipo, "baixar"); err != nil {
		return err
	}
	if err := perms.Require(ctx, permLanc(tipo, "criar")); err != nil {
		return err
	}
	if err := jaResolvida(l); err != nil {
		return err
	}
	desc := strings.TrimSpace(in.Descricao)
	if desc == "" {
		desc = l.Descricao
	}
	if r := []rune(desc); len(r) > 200 {
		desc = string(r[:200])
	}
	pago := true
	lanc, err := s.criarTx(ctx, tx, tipo, LancamentoInput{Descricao: desc, Competencia: l.Data, Vencimento: l.Data, Valor: num.S2(l.valor.Abs()),
		PessoaID: in.PessoaID, FuncionarioID: in.FuncionarioID, PlanoContaID: &in.PlanoContaID, CentroCustoID: in.CentroCustoID,
		FormaPagamentoID: in.FormaPagamentoID, ContaBancariaID: l.contaID, Observacao: in.Observacao, Pago: &pago, DataPagamento: l.Data})
	if err != nil {
		return err
	}
	baixa, err := baixaAtiva(ctx, tx, lanc.ID)
	if err != nil {
		return err
	}
	if err := marcarConciliada(ctx, tx, l, lanc.ID, &baixa, true, true, regra, regraID); err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "extrato", extratoID, "linha_lancamento_criado", map[string]any{"linha": l.ID, "lancamento": lanc.Numero, "valor": num.S2(l.valor.Abs())}); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", lanc.ID, "conciliado", map[string]any{"extrato": extratoID, "linha": l.ID, "criado_pela_linha": true})
}

// IgnorarLinha tira a linha da fila (tarifa que não precisa de lançamento, saldo anterior…). Dá para desfazer.
func (s *Service) IgnorarLinha(ctx context.Context, extratoID, linhaID uuid.UUID) (ExtratoLinhaBancaria, error) {
	var out ExtratoLinhaBancaria
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := travarLinha(ctx, tx, extratoID, linhaID)
		if err != nil {
			return err
		}
		if err := exigir(ctx, l.tipo(), "baixar"); err != nil {
			return err
		}
		if err := jaResolvida(l); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE extrato_linhas SET situacao = 'ignorada', resolvida_em = now(), resolvida_por = $2 WHERE id = $1`, l.ID, authctx.Atual(ctx).Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "extrato", extratoID, "linha_ignorada", map[string]any{"linha": l.ID}); err != nil {
			return err
		}
		out, err = relida(ctx, tx, l.ID)
		return err
	})
	return out, err
}

// DesfazerLinha devolve a linha para a fila. Se a baixa nasceu da conciliação, ela é estornada; se o lançamento
// nasceu da linha, ele também é cancelado (não sobra um lançamento em aberto sem origem).
func (s *Service) DesfazerLinha(ctx context.Context, extratoID, linhaID uuid.UUID) (ExtratoLinhaBancaria, error) {
	var out ExtratoLinhaBancaria
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := travarLinha(ctx, tx, extratoID, linhaID)
		if err != nil {
			return err
		}
		if err := desfazerLinhaTx(ctx, tx, extratoID, l); err != nil {
			return err
		}
		out, err = relida(ctx, tx, l.ID)
		return err
	})
	return out, err
}

// desfazerLinhaTx é o miolo de DesfazerLinha para uma linha já travada. A linha agrupada (uma linha, vários
// lançamentos) estorna a baixa de cada item.
func desfazerLinhaTx(ctx context.Context, tx pgx.Tx, extratoID uuid.UUID, l linhaTravada) error {
	if err := exigir(ctx, l.tipo(), "baixar"); err != nil {
		return err
	}
	switch l.Situacao {
	case "pendente":
		return apperr.Conflict("Esta linha está pendente: não há o que desfazer.")
	case "conciliada":
		if l.Agrupada {
			rows, err := tx.Query(ctx, `SELECT lancamento_id, baixa_id FROM extrato_linha_itens WHERE linha_id = $1 ORDER BY lancamento_id`, l.ID)
			if err != nil {
				return err
			}
			type par struct{ lanc, baixa uuid.UUID }
			itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (par, error) {
				var p par
				return p, r.Scan(&p.lanc, &p.baixa)
			})
			if err != nil {
				return err
			}
			if err := soltarCartoesDaLinha(ctx, tx, l.ID); err != nil { // CON-01: o repasse volta para a fila
				return err
			}
			for _, it := range itens {
				x, err := carregar(ctx, tx, "", it.lanc, true)
				if err != nil {
					return err
				}
				if _, err := estornarBaixaTx(ctx, tx, x, &it.baixa); err != nil {
					return err
				}
				if err := audit.Log(ctx, tx, "lancamento", x.ID, "conciliacao_desfeita", map[string]any{"extrato": extratoID, "linha": l.ID}); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM extrato_linha_itens WHERE linha_id = $1`, l.ID); err != nil {
				return err
			}
			break
		}
		x, err := carregar(ctx, tx, "", *l.LancamentoID, true)
		if err != nil {
			return err
		}
		if l.BaixaCriada && l.BaixaID != nil {
			if _, err := estornarBaixaTx(ctx, tx, x, l.BaixaID); err != nil {
				return err
			}
		}
		if l.LancamentoCriado {
			x, err = carregar(ctx, tx, "", x.ID, true)
			if err != nil {
				return err
			}
			if x.CanceladoEm == nil && x.Pago.IsZero() {
				if err := conferirFechamento(ctx, tx, x.Competencia); err != nil { // OE-01
					return err
				}
				if err := cobrancaOnlineImpede(ctx, tx, x.ID, "desfazer a conciliação"); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE lancamentos SET cancelado_em = now(), updated_at = now() WHERE id = $1`, x.ID); err != nil {
					return err
				}
				if err := audit.Log(ctx, tx, "lancamento", x.ID, "cancelado", map[string]any{"motivo": "conciliação desfeita"}); err != nil {
					return err
				}
			}
		}
		if err := audit.Log(ctx, tx, "lancamento", x.ID, "conciliacao_desfeita", map[string]any{"extrato": extratoID, "linha": l.ID}); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE extrato_linhas SET situacao = 'pendente', lancamento_id = NULL, baixa_id = NULL, baixa_criada = false, lancamento_criado = false,
			agrupada = false, lote_id = NULL, regra_id = NULL, regra = '', resolvida_em = NULL, resolvida_por = NULL WHERE id = $1`, l.ID); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "extrato", extratoID, "linha_desfeita", map[string]any{"linha": l.ID, "estava": l.Situacao})
}
