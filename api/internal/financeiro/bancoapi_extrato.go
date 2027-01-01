package financeiro

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/financeiro/ofx"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// Extrato pela API do banco (F-20): vira o mesmo extrato da conciliação por OFX (mesma tabela, mesma deduplicação por chave, mesmas
// regras automáticas). Roda por dia, sozinho, e sob demanda na tela de Conciliação.

const (
	janelaExtratoPadrao = 30
	janelaExtratoMax    = 90
	sobreposicaoExtrato = 3 // dias que a próxima busca volta, para pegar lançamentos que o banco inclui com atraso
)

type BancoAPIExtratoInput struct {
	Dias int `json:"dias,omitempty" required:"false" minimum:"1" maximum:"90" doc:"Quantos dias para trás buscar. Padrão: desde a última busca (ou 30 dias na primeira vez)"`
}

// SincronizarExtratoAPI busca o extrato do banco e importa o que for novo.
func (s *Service) SincronizarExtratoAPI(ctx context.Context, contaID uuid.UUID, in BancoAPIExtratoInput) (ExtratoImportado, error) {
	if err := exigirExtrato(ctx); err != nil {
		return ExtratoImportado{}, err
	}
	return s.sincronizarExtrato(ctx, contaID, in.Dias)
}

func (s *Service) sincronizarExtrato(ctx context.Context, contaID uuid.UUID, dias int) (ExtratoImportado, error) {
	var c *conexaoRow
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterConta(ctx, tx, contaID); err != nil {
			return err
		}
		var err error
		c, err = conexaoDaConta(ctx, tx, contaID, false)
		return err
	})
	if err != nil {
		return ExtratoImportado{}, err
	}
	_, banco, err := s.clienteDaConexao(c, "extrato")
	if err != nil {
		return ExtratoImportado{}, err
	}
	ate := br.HojeData()
	de := ate.AddDate(0, 0, -janelaExtratoPadrao)
	switch {
	case dias > 0:
		de = ate.AddDate(0, 0, -min(dias, janelaExtratoMax))
	case c.ExtratoAte != nil:
		de = c.ExtratoAte.AddDate(0, 0, -sobreposicaoExtrato)
		if limite := ate.AddDate(0, 0, -janelaExtratoMax); de.Before(limite) {
			de = limite
		}
	}
	cx, cancela := context.WithTimeout(ctx, 60*time.Second)
	defer cancela()
	ext, errBanco := banco.Extrato(cx, de, ate)
	registrar := func(msg string, ok bool) {
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			if ok {
				_, e := tx.Exec(ctx, `UPDATE banco_api_conexoes SET extrato_ate = $2, extrato_sync_em = now(), extrato_erro = '' WHERE id = $1`, c.ID, ate)
				return e
			}
			_, e := tx.Exec(ctx, `UPDATE banco_api_conexoes SET extrato_sync_em = now(), extrato_erro = $2 WHERE id = $1`, c.ID, msg)
			return e
		})
	}
	if errBanco != nil {
		e := erroDoBanco(errBanco)
		registrar(mensagemDe(e), false)
		return ExtratoImportado{}, e
	}
	var out ExtratoImportado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, "extrato:"+contaID.String()); err != nil {
			return err
		}
		x := extratoDaAPI(ext, de, ate)
		a, err := analisarExtrato(ctx, tx, contaID, x)
		if err != nil {
			return err
		}
		for i, n := range a.novas {
			if d := chaveDocumento(n.Documento); br.ValidDoc(d) {
				a.novas[i].doc = d
			}
		}
		loja := authctx.Atual(ctx).LojaID
		if loja == uuid.Nil {
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT loja_id FROM conta_bancaria_lojas WHERE conta_id = $1 ORDER BY loja_id LIMIT 1), (SELECT id FROM lojas ORDER BY created_at LIMIT 1))`, contaID).Scan(&loja); err != nil {
				return err
			}
		}
		nome := fmt.Sprintf("API %s %s a %s", nomeBanco(c.Banco), br.DataBRDe(de), br.DataBRDe(ate))
		out, err = s.gravarExtrato(ctx, tx, contaID, nome, a, loja)
		return err
	})
	if err != nil {
		registrar(mensagemDe(err), false)
		return out, err
	}
	registrar("", true)
	return out, nil
}

// extratoDaAPI converte o extrato do banco no formato interno da conciliação (valor com sinal, chave estável por lançamento).
func extratoDaAPI(e bancoapi.Extrato, de, ate time.Time) *ofx.Extrato {
	x := &ofx.Extrato{Formato: "api", Moeda: "BRL", Banco: "API", Inicio: de, Fim: ate}
	vistos := map[string]int{}
	for _, l := range e.Lancamentos {
		if l.Valor.IsZero() {
			x.Descartadas++
			continue
		}
		chave := l.ID
		if chave == "" {
			chave = hash8(l.Data.Format("2006-01-02"), l.Valor.StringFixed(2), l.Descricao)
		}
		if vistos[chave]++; vistos[chave] > 1 {
			chave = fmt.Sprintf("%s~%d", chave, vistos[chave])
		}
		data := l.Data
		if data.IsZero() {
			data = ate
		}
		x.Transacoes = append(x.Transacoes, ofx.Transacao{Chave: chave, FITID: chave, Tipo: l.Tipo, Data: data, Valor: l.Valor, Descricao: l.Descricao, Documento: l.Documento})
	}
	return x
}
