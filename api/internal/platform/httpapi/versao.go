package httpapi

import "time"

// VersaoQuery leva a precondição em operações que não recebem um corpo JSON.
type VersaoQuery struct {
	Versao time.Time `query:"versao" doc:"Envie o atualizado_em lido no GET para evitar editar uma versão desatualizada (409)."`
}

func (q VersaoQuery) VersaoEsperada() *time.Time {
	if q.Versao.IsZero() {
		return nil
	}
	return &q.Versao
}

// VersaoHeader devolve a versão em respostas cujo corpo existente deve ser preservado.
type VersaoHeader struct {
	AtualizadoEm string `header:"X-Atualizado-Em" doc:"Versão do item após a gravação, em RFC 3339"`
}

func HeaderVersao(atual time.Time) VersaoHeader {
	if atual.IsZero() {
		return VersaoHeader{}
	}
	return VersaoHeader{AtualizadoEm: atual.Format(time.RFC3339Nano)}
}
