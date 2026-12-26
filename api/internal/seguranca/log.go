package seguranca

import "log/slog"

func slogErro(oque string, err error) { slog.Error("segurança: falha ao "+oque, "err", err) }
