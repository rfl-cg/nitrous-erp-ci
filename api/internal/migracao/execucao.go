package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// tamanhoBloco: linhas por transação. A numeração (contadores) fica travada até o fim do bloco, então ele tem de caber em
// segundos: pessoas gravam em lote (cerca de 1 ms por linha); itens e contas passam pelos services, linha a linha (cerca de 15 ms).
func tamanhoBloco(t Tipo) int {
	if t == Pessoas || t == Saldos {
		return 250
	}
	return 50
}

// errDesfazer faz a transação da prévia voltar atrás: a prévia roda o que a importação roda e não grava nada.
var errDesfazer = errors.New("migracao: bloco da prévia desfeito")

// Previa roda a importação inteira numa transação que é desfeita no fim: o que ela aponta é o que a confirmação grava (inclusive
// linhas repetidas na planilha), sem deixar nada nos cadastros. Os códigos sequenciais são simulados (db.ComSimulacao), então ela
// não toca nos contadores reais nem trava a numeração de quem está usando o sistema. Só o mapeamento, os parâmetros e os erros
// ficam guardados no lote.
func (s *Service) Previa(ctx context.Context, id uuid.UUID, mapa map[string]string, p *ParametrosMigracao) (PreviaMigracao, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return PreviaMigracao{}, err
	}
	var l lote
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if l, err = s.carregar(ctx, tx, id, true); err != nil {
			return err
		}
		if l.Status != "mapeamento" {
			return apperr.Conflict("Este lote já foi importado ou está sendo importado.")
		}
		if mapa != nil {
			l.Mapeamento = mapa
		}
		if p != nil {
			l.Parametros = *p
		}
		if l.Mapeamento, err = validarMapa(l.Tipo, l.Colunas, l.Mapeamento); err != nil {
			return err
		}
		if err := validarParametros(l.Tipo, l.Parametros); err != nil {
			return err
		}
		if err := s.exigir(ctx, l.Tipo, l.Parametros); err != nil {
			return err
		}
		if err := s.recusarReimportacao(ctx, tx, l); err != nil {
			return err
		}
		mb, _ := json.Marshal(l.Mapeamento)
		pb, _ := json.Marshal(l.Parametros)
		if _, err = tx.Exec(ctx, `UPDATE migracoes SET mapeamento = $2, parametros = $3 WHERE id = $1`, id, mb, pb); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_planilha", id, "mapeamento_salvo", map[string]any{"tipo": l.Tipo})
	})
	if err != nil {
		return PreviaMigracao{}, err
	}
	res, err := s.prever(ctx, l)
	if err != nil {
		return PreviaMigracao{}, err
	}
	cortados := res.erros[:min(len(res.erros), maxErros)]
	if cortados == nil {
		cortados = []ErroMigracao{} // o JSON "null" não é um array: a retomada concatena nesta coluna
	}
	eb, _ := json.Marshal(cortados)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE migracoes SET qtd_erros = $2, erros = $3 WHERE id = $1 AND status = 'mapeamento'`, id, res.linhasComErro(), eb)
		return err
	})
	return res.previa(), err
}

func (s *Service) prever(ctx context.Context, l lote) (resultado, error) {
	if l.Tipo == Pessoas {
		if err := s.cad.GarantirConfig(ctx); err != nil {
			return resultado{}, err
		}
	}
	ctx = db.ComSimulacao(ctx)
	e := s.novaExecucao(l)
	res := resultado{total: len(l.rows)}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := e.bloco(ctx, tx, 0, len(l.rows))
		if err != nil {
			return err
		}
		res.somar(r)
		return errDesfazer
	})
	if err != nil && !errors.Is(err, errDesfazer) {
		return res, err
	}
	return res, nil
}

// PreviaDireta é a prévia sem lote guardado: lê a planilha, liga as colunas (as informadas ou as sugeridas), roda e desfaz.
// Serve ao MCP e a quem quer só conferir um arquivo; não grava nada, nem o lote.
func (s *Service) PreviaDireta(ctx context.Context, tipo Tipo, arquivo string, data []byte, mapa map[string]string, p ParametrosMigracao) (PreviaMigracao, error) {
	if !tipo.valido() {
		return PreviaMigracao{}, apperr.Invalid(map[string]string{"tipo": "Use pessoas, itens, saldos ou contas."})
	}
	if err := validarParametros(tipo, p); err != nil {
		return PreviaMigracao{}, err
	}
	if err := s.exigir(ctx, tipo, p); err != nil {
		return PreviaMigracao{}, err
	}
	rows, err := lerArquivo(arquivo, data)
	if err != nil {
		return PreviaMigracao{}, err
	}
	l := lote{LoteMigracao: LoteMigracao{ID: uuid.Must(uuid.NewV7()), Tipo: tipo, Arquivo: arquivo, Colunas: rows[0], Parametros: p, Total: len(rows) - 1}, rows: rows[1:]}
	if len(mapa) == 0 {
		mapa = sugerir(tipo, l.Colunas)
	}
	if l.Mapeamento, err = validarMapa(tipo, l.Colunas, mapa); err != nil {
		return PreviaMigracao{}, err
	}
	l.chave = token.HashHexDe(data)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return s.recusarReimportacao(ctx, tx, l) }); err != nil {
		return PreviaMigracao{}, err
	}
	res, err := s.prever(ctx, l)
	return res.previa(), err
}

// chaveDoLote identifica a planilha para quem a recebe: o arquivo mais o destino (loja do saldo, tipo da conta).
// Saldos e contas com a mesma chave só entram uma vez.
func chaveDoLote(l lote, lojaID uuid.UUID) string {
	return token.HashHex(string(l.Tipo) + "|" + l.chave + "|" + lojaID.String() + "|" + l.Parametros.TipoConta)
}

func (s *Service) recusarReimportacao(ctx context.Context, tx pgx.Tx, l lote) error {
	if l.Tipo != Saldos && l.Tipo != Contas {
		return nil
	}
	loja, err := lojaDoSaldo(ctx, l)
	if err != nil {
		return err
	}
	var quando time.Time
	err = tx.QueryRow(ctx, `SELECT concluida_at FROM migracoes WHERE tipo = $1 AND chave = $2 AND status = 'concluida' AND id <> $3 LIMIT 1`,
		string(l.Tipo), chaveDoLote(l, loja), l.ID).Scan(&quando)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	o := "Saldos de estoque"
	if l.Tipo == Contas {
		o = "Contas em aberto"
	}
	return apperr.Conflict(fmt.Sprintf("Esta planilha já foi importada em %s. %s não podem ser importados duas vezes; para correções, ajuste diretamente no sistema.", br.DataHoraBRDe(quando), o))
}

func lojaDoSaldo(ctx context.Context, l lote) (uuid.UUID, error) {
	if l.Tipo != Saldos {
		return uuid.Nil, nil
	}
	if l.Parametros.LojaID != nil {
		return *l.Parametros.LojaID, nil
	}
	pr := authctx.Atual(ctx)
	return pr.LojaID, nil
}

// Confirmar grava o lote em blocos de tamanhoBloco(tipo) linhas, cada um numa transação que também registra o progresso
// (proxima_linha, contadores e erros). Nenhuma trava (numeração, por exemplo) dura mais que um bloco. Se um bloco falhar por
// problema de infraestrutura, o que já foi gravado fica, o lote fica "importando" e uma nova chamada recomeça do bloco que
// falhou, sem repetir nada. Linhas com erro de dados ficam de fora e vão para o relatório. Um bloqueio de sessão impede duas
// importações do mesmo tipo ao mesmo tempo na empresa.
func (s *Service) Confirmar(ctx context.Context, id uuid.UUID) (LoteMigracao, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return LoteMigracao{}, err
	}
	var l lote
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if l, err = s.carregar(ctx, tx, id, false); err != nil {
			return err
		}
		if l.Status == "concluida" {
			return apperr.Conflict("Este lote já foi importado.")
		}
		if l.Mapeamento, err = validarMapa(l.Tipo, l.Colunas, l.Mapeamento); err != nil {
			return err
		}
		if err := validarParametros(l.Tipo, l.Parametros); err != nil {
			return err
		}
		return s.exigir(ctx, l.Tipo, l.Parametros)
	})
	if err != nil {
		return LoteMigracao{}, err
	}
	pr := authctx.Atual(ctx)
	conn, err := s.db.App.Acquire(ctx)
	if err != nil {
		return LoteMigracao{}, err
	}
	defer conn.Release()
	chave := pr.TenantID.String() + "|" + string(l.Tipo)
	var livre bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, chave).Scan(&livre); err != nil {
		return LoteMigracao{}, err
	}
	if !livre {
		return LoteMigracao{}, apperr.Conflict("Já há uma importação deste tipo em andamento na empresa. Aguarde a conclusão e tente novamente.")
	}
	defer func() {
		// O lock é da sessão, e a conexão volta ao pool sem reset: se o unlock falhar, a conexão é descartada (Hijack + Close),
		// senão o lock ficaria preso e toda importação deste tipo cairia em «em andamento». Release depois do Hijack não faz nada.
		semCancelar := context.WithoutCancel(ctx)
		if _, err := conn.Exec(semCancelar, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, chave); err != nil {
			slog.WarnContext(semCancelar, "migração: advisory unlock falhou; conexão descartada", "erro", err)
			_ = conn.Hijack().Close(semCancelar)
		}
	}()

	if l.Tipo == Pessoas { // fora dos blocos: a linha de configuração nova não pode ficar presa na transação do primeiro bloco
		if err := s.cad.GarantirConfig(ctx); err != nil {
			return LoteMigracao{}, err
		}
	}

	e := s.novaExecucao(l)
	for {
		concluido := false
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			var status string
			var de int
			if err := tx.QueryRow(ctx, `SELECT status, proxima_linha FROM migracoes WHERE id = $1 FOR UPDATE`, id).Scan(&status, &de); err != nil {
				return err
			}
			if status == "concluida" {
				return apperr.Conflict("Este lote já foi importado.")
			}
			if de == 0 {
				if err := s.recusarReimportacao(ctx, tx, l); err != nil {
					return err
				}
				// os erros guardados pela prévia dão lugar aos da importação de verdade
				if _, err := tx.Exec(ctx, `UPDATE migracoes SET erros = '[]', qtd_erros = 0, criados = 0, atualizados = 0 WHERE id = $1`, id); err != nil {
					return err
				}
			}
			ate := min(de+tamanhoBloco(l.Tipo), len(l.rows))
			r, err := e.bloco(ctx, tx, de, ate)
			if err != nil {
				return err
			}
			if r.erros == nil {
				r.erros = []ErroMigracao{}
			}
			eb, _ := json.Marshal(r.erros)
			concluido = ate >= len(l.rows)
			if !concluido {
				_, err = tx.Exec(ctx, `UPDATE migracoes SET status = 'importando', proxima_linha = $2, criados = criados + $3, atualizados = atualizados + $4, qtd_erros = qtd_erros + $5,
					erros = CASE WHEN jsonb_typeof(erros) <> 'array' THEN $6::jsonb WHEN jsonb_array_length(erros) >= $7 THEN erros ELSE erros || $6::jsonb END WHERE id = $1`, id, ate, r.criar, r.atualizar, r.linhasComErro(), eb, maxErros)
				return err
			}
			loja, err := lojaDoSaldo(ctx, l)
			if err != nil {
				return err
			}
			var lojaCol *uuid.UUID
			if loja != uuid.Nil {
				lojaCol = &loja
			}
			_, err = tx.Exec(ctx, `UPDATE migracoes SET status = 'concluida', proxima_linha = $2, chave = $3, loja_id = $4, criados = criados + $5, atualizados = atualizados + $6, qtd_erros = qtd_erros + $7,
				erros = CASE WHEN jsonb_typeof(erros) <> 'array' THEN $8::jsonb WHEN jsonb_array_length(erros) >= $9 THEN erros ELSE erros || $8::jsonb END, linhas = '[]', concluida_at = now() WHERE id = $1`,
				id, ate, chaveDoLote(l, loja), lojaCol, r.criar, r.atualizar, r.linhasComErro(), eb, maxErros)
			if err != nil {
				return err
			}
			// uma linha pela importação inteira, no bloco que a conclui
			return audit.Log(ctx, tx, "migracao_planilha", id, "importada", map[string]any{"tipo": l.Tipo, "linhas": len(l.rows)})
		})
		if err != nil {
			return LoteMigracao{}, err
		}
		if concluido {
			break
		}
	}
	var out LoteMigracao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.carregar(ctx, tx, id, false)
		out = l.tela()
		return err
	})
	return out, err
}
