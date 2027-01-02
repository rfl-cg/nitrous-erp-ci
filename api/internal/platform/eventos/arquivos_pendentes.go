package eventos

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
)

// ApagadorDeArquivos é o que a varredura precisa do armazenamento (storage.Storage serve).
type ApagadorDeArquivos interface {
	Delete(ctx context.Context, key string) error
}

const loteArquivosPendentes = 200

// varrerArquivosPendentes tenta apagar do armazenamento os arquivos de dados pessoais que a anonimização (CAD-02) deixou na fila de
// remoção e cuja primeira tentativa falhou. Cada falha é registrada (log e Sentry) e a chave fica para a próxima passagem.
func (x *Despachante) varrerArquivosPendentes(ctx context.Context) {
	if x.Arquivos == nil {
		return
	}
	var chaves []string
	if err := x.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT storage_key FROM arquivos_remocao_pendente ORDER BY criado_em LIMIT $1`, loteArquivosPendentes)
		if err != nil {
			return err
		}
		chaves, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		slog.ErrorContext(ctx, "eventos: listar arquivos a excluir", "err", err)
		return
	}
	ApagarPendentes(ctx, x.db, x.Arquivos, chaves)
}

// ApagarPendentes apaga do armazenamento chaves que já estão na fila de remoção e tira da fila as que saíram; a que falhar fica para a
// varredura diária. É a varredura e também quem apaga muitos arquivos de uma vez, fora do pedido.
func ApagarPendentes(ctx context.Context, d *db.DB, arquivos ApagadorDeArquivos, chaves []string) {
	for _, k := range chaves {
		erro := arquivos.Delete(ctx, k)
		if errors.Is(erro, fs.ErrNotExist) { // já não existe: sai da fila
			erro = nil
		}
		if erro != nil {
			observ.Falha(ctx, "eventos.apagar_arquivo_pendente", erro)
			slog.ErrorContext(ctx, "eventos: arquivo de dado pessoal não excluído (tenta novamente)", "key", k, "err", erro)
		}
		_ = d.TxRegistrando(ctx, "eventos.arquivo_pendente.atualiza_fila", func(tx pgx.Tx) error {
			if erro == nil {
				_, err := tx.Exec(ctx, `DELETE FROM arquivos_remocao_pendente WHERE storage_key = $1`, k)
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE arquivos_remocao_pendente SET tentativas = tentativas + 1, erro = $2 WHERE storage_key = $1`, k, erro.Error())
			return err
		})
	}
}
