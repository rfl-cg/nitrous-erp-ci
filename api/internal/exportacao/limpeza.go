package exportacao

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
)

const (
	atrasoInicial = 2 * time.Minute
	intervalo     = time.Hour
)

// garantirPasta cria a pasta própria dos ZIP em montagem.
func (s *Service) garantirPasta() error {
	if s.tmpDir == "" {
		return nil
	}
	return os.MkdirAll(s.tmpDir, 0o700)
}

// varrerPasta apaga o que sobrou na pasta dos ZIP em montagem (a API morreu no meio de uma exportação). Roda na subida, antes de qualquer
// montagem, então nada ali está em uso.
func (s *Service) varrerPasta() {
	if s.tmpDir == "" {
		return
	}
	itens, err := os.ReadDir(s.tmpDir)
	if err != nil {
		return
	}
	for _, it := range itens {
		_ = os.RemoveAll(filepath.Join(s.tmpDir, it.Name()))
	}
}

// Iniciar liga a rotina que apaga os ZIP vencidos (7 dias) e dá como falhada a exportação que ficou «gerando» (a API reiniciou no meio).
// Na subida varre a pasta temporária e dá como falhado tudo o que estava «gerando» (só há uma instância: nada continua rodando). Depois
// roda de hora em hora. O canal devolvido só fecha quando a rotina para e as montagens em andamento terminam (parada limpa).
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	s.varrerPasta()
	aSubida := true
	rotina := jobs.Rotina{Rotulo: "exportação da empresa: limpeza", Monitor: observ.MonitorIntervalo("exportacao-empresa", intervalo, 15, 60), AtrasoInicial: atrasoInicial, Intervalo: intervalo}
	laco := jobs.Periodica(ctx, rotina, func(ctx context.Context) error {
		primeira := aSubida
		aSubida = false
		return s.limpar(ctx, primeira)
	})
	pronto := make(chan struct{})
	jobs.Go(ctx, "exportação da empresa: parada", func() {
		defer close(pronto)
		<-laco
		s.jobs.Wait() // as montagens em andamento terminam antes da parada limpa
	})
	return pronto
}

// Limpar faz uma rodada: o papel nitrous_sys só descobre quais empresas têm o que limpar; ler e apagar é sob RLS, empresa por empresa.
func (s *Service) Limpar(ctx context.Context) error { return s.limpar(ctx, false) }

// limpar: aSubida dá como falhado todo «gerando» (ninguém o está montando); nas rodadas normais só o que começou há mais de uma hora, e
// nunca o que ainda espera na fila.
func (s *Service) limpar(ctx context.Context, aSubida bool) error {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM exportacoes_empresa`)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Exportação da empresa (limpeza)", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		if err := s.limparEmpresa(c, aSubida); err != nil {
			slog.ErrorContext(c, "exportação da empresa: limpar empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

func (s *Service) limparEmpresa(ctx context.Context, aSubida bool) error {
	type vencida struct {
		id    uuid.UUID
		chave string
	}
	var vencidas []vencida
	var orfas []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Quem morreu no meio: vira «falhou» e o ZIP que já tivesse sido guardado (a chave vai para a linha antes) é apagado.
		mortas, err := tx.Query(ctx, `UPDATE exportacoes_empresa e SET status = 'falhou', erro = 'A geração foi interrompida. Solicite novamente.', arquivo = '', updated_at = now()
			FROM (SELECT id, arquivo FROM exportacoes_empresa) v
			WHERE e.id = v.id AND e.status = 'gerando' AND ($1 OR (e.iniciado_em IS NOT NULL AND e.iniciado_em < now() - make_interval(secs => $2)))
			RETURNING v.arquivo`, aSubida, maxGerando.Seconds())
		if err != nil {
			return err
		}
		for mortas.Next() {
			var k string
			if err := mortas.Scan(&k); err != nil {
				mortas.Close()
				return err
			}
			if k != "" {
				orfas = append(orfas, k)
			}
		}
		mortas.Close()
		if err := mortas.Err(); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, arquivo FROM exportacoes_empresa WHERE status = 'pronta' AND arquivo <> '' AND expira_em < now()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v vencida
			if err := rows.Scan(&v.id, &v.chave); err != nil {
				return err
			}
			vencidas = append(vencidas, v)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	for _, k := range orfas {
		if err := s.st.Delete(ctx, k); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.WarnContext(ctx, "exportação da empresa: excluir o ZIP órfão", "chave", k, "erro", err)
		}
	}
	for _, v := range vencidas {
		// Só marca como expirada o que o armazenamento já apagou (ou nunca teve): se a remoção falhar, a próxima rodada tenta de novo.
		if err := s.st.Delete(ctx, v.chave); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.WarnContext(ctx, "exportação da empresa: excluir o ZIP vencido", "id", v.id, "erro", err)
			continue
		}
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET status = 'expirada', arquivo = '', updated_at = now() WHERE id = $1`, v.id)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
