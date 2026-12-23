package eventos

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5"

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
		slog.Error("eventos: listar arquivos a apagar", "err", err)
		return
	}
	for _, k := range chaves {
		erro := x.Arquivos.Delete(ctx, k)
		if errors.Is(erro, fs.ErrNotExist) { // já não existe: sai da fila
			erro = nil
		}
		if erro != nil {
			observ.Falha(ctx, "eventos.apagar_arquivo_pendente", erro)
			slog.Error("eventos: arquivo de dado pessoal não apagado (tenta de novo)", "key", k, "err", erro)
		}
		_ = x.db.TxRegistrando(ctx, "eventos.arquivo_pendente.atualiza_fila", func(tx pgx.Tx) error {
			if erro == nil {
				_, err := tx.Exec(ctx, `DELETE FROM arquivos_remocao_pendente WHERE storage_key = $1`, k)
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE arquivos_remocao_pendente SET tentativas = tentativas + 1, erro = $2 WHERE storage_key = $1`, k, erro.Error())
			return err
		})
	}
}
