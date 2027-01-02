package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/storage"
)

// storageCopia copia o diretório de uploads para o bucket (STO-01). Idempotente: o que já está lá, igual, é pulado; nada é
// apagado no bucket. Usa NITROUS_UPLOAD_DIR e as variáveis NITROUS_S3_*.
func storageCopia(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("storage-copia", flag.ContinueOnError)
	simular := fs.Bool("simular", false, "só conta o que seria copiado")
	verificar := fs.Bool("verificar", false, "relê cada objeto copiado e confere o SHA-256")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dst, err := storage.S3DeConfig(cfg)
	if err != nil {
		return err
	}
	res, err := storage.CopiarDisco(ctx, cfg.UploadDir, dst, storage.OpcoesCopia{
		SoSimular: *simular, Verificar: *verificar,
		Log: func(f string, a ...any) { slog.InfoContext(ctx, fmt.Sprintf(f, a...)) },
	})
	slog.InfoContext(ctx, "cópia concluída", "copiados", res.Copiados, "iguais", res.Iguais, "ignorados", res.Ignorados, "falhas", res.Falhas, "bytes", res.Bytes, "simulado", *simular)
	if err != nil {
		return err
	}
	if res.Falhas > 0 {
		return fmt.Errorf("%d arquivo(s) não foram copiados; rode de novo (é idempotente)", res.Falhas)
	}
	return nil
}
