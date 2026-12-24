package eventos

import "context"

type semEventosChave struct{}

// SemEventos marca o contexto de quem grava dados que não podem avisar ninguém (DEMO-01, dados de exemplo): Publicar,
// PublicarNaLoja e DeAuditoria (a ponte de audit.Log) não publicam nada. Assim a carga e a remoção dos dados de exemplo não chegam
// aos webhooks da empresa, ao sino, aos avisos por e-mail nem aos outros consumidores (nada sai para fora, regra 9). O dado grava
// normalmente; só o evento deixa de existir. O contexto vale só para a chamada em que foi passado: nenhuma rota de API ou MCP o liga.
func SemEventos(ctx context.Context) context.Context {
	return context.WithValue(ctx, semEventosChave{}, true)
}

func semEventos(ctx context.Context) bool {
	v, _ := ctx.Value(semEventosChave{}).(bool)
	return v
}
