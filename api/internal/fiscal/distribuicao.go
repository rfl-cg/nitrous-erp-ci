package fiscal

import "context"

type EmissorDestinatario interface {
	Manifestar(context.Context, Evento, string) (Retorno, error)
	Distribuir(context.Context, string, string) (Distribuicao, error)
}

// EmissorXMLPorChave baixa do Ambiente Nacional o nfeProc de uma chave (distribuição por chave, consChNFe). É o que o Adotar da
// conciliação usa (X-09d): o XML autorizado da outra chave vem da SEFAZ, nunca de um arquivo enviado por quem opera a tela.
type EmissorXMLPorChave interface {
	BaixarXMLPorChave(ctx context.Context, cnpj, chave string) (Distribuicao, error)
}

type DocumentoDFe struct {
	NSU, Schema string
	XML         []byte
}
type Distribuicao struct {
	CStat                  int
	Motivo, UltNSU, MaxNSU string
	Documentos             []DocumentoDFe
}

func (Simulado) Manifestar(ctx context.Context, e Evento, tipo string) (Retorno, error) {
	return sim(ctx, 135, e.Chave)
}
func (Simulado) Distribuir(ctx context.Context, cnpj, nsu string) (Distribuicao, error) {
	return Distribuicao{CStat: 137, Motivo: "SIMULAÇÃO — sem valor fiscal", UltNSU: nsu, MaxNSU: nsu}, ctx.Err()
}
