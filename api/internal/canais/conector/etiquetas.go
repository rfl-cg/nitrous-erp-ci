package conector

import "context"

// Formatos de etiqueta que o Nitrous pede ao canal.
const (
	EtiquetaPDF = "pdf"
	EtiquetaZPL = "zpl"
)

// Arquivo é um arquivo devolvido pelo canal (a etiqueta, já pronta para imprimir).
type Arquivo struct {
	Nome  string
	Tipo  string // tipo de mídia: application/pdf, text/plain
	Dados []byte
}

// SituacaoEtiqueta diz se o envio já pode ter a etiqueta impressa. Motivo é o texto em português que o vendedor entende quando
// Pronta é falso (nota fiscal pendente, envio cancelado, Full…).
type SituacaoEtiqueta struct {
	Pronta   bool
	Impressa bool // o canal já registra a etiqueta como impressa
	Motivo   string
}

// Etiquetador é o que um conector oferece, além do contrato base, quando o canal entrega etiqueta de envio (CV-10). Quem não
// implementa não tem etiqueta: o service responde «o canal não oferece este recurso». O conector junta as etiquetas numa peça só
// (o Mercado Livre já devolve um PDF único; outro canal que entregue uma por envio junta antes de devolver).
type Etiquetador interface {
	// Etiqueta consulta o envio e diz se a etiqueta está liberada.
	SituacaoEtiqueta(ctx context.Context, c Credencial, envioID string) (SituacaoEtiqueta, error)
	// Etiquetas devolve num só arquivo as etiquetas dos envios (todos já liberados), no formato EtiquetaPDF ou EtiquetaZPL.
	Etiquetas(ctx context.Context, c Credencial, envios []string, formato string) (Arquivo, error)
	// MaxEtiquetas é quantos envios cabem numa chamada de Etiquetas.
	MaxEtiquetas() int
}
