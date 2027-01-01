package seguranca

import (
	"context"
	"log/slog"
)

func slogErro(ctx context.Context, oque string, err error) {
	slog.ErrorContext(ctx, "segurança: falha ao "+oque, "err", err)
}
