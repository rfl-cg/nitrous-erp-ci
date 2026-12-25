package observ

import "log/slog"

// OpcoesLog é a opção do handler do log do processo (cmd/nitrous): todo erro e todo campo «err/erro/error» passa por Mascarar
// (SEG-11). Cobre de uma vez os ~200 slog.X("...", "err", err) do projeto, em vez de cada um lembrar de mascarar; a lista de
// padrões continua uma só (RedigirPII). O que ajuda a depurar (SQLSTATE, nome da constraint, tabela) não é dado pessoal e fica.
func OpcoesLog() *slog.HandlerOptions {
	return &slog.HandlerOptions{ReplaceAttr: mascararAtributo}
}

func mascararAtributo(_ []string, a slog.Attr) slog.Attr {
	switch a.Value.Kind() {
	case slog.KindAny:
		if err, ok := a.Value.Any().(error); ok && err != nil {
			return slog.String(a.Key, Mascarar(err.Error()))
		}
	case slog.KindString:
		switch a.Key {
		case "err", "erro", "error":
			return slog.String(a.Key, Mascarar(a.Value.String()))
		}
	}
	return a
}
